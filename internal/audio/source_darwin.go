//go:build darwin

package audio

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"syscall"
	"time"
)

const helperName = "audiocap"

// darwinSource drives native/audiocap, a Swift helper built on
// ScreenCaptureKit. The helper owns the capture session; Go only reads PCM
// from its stdout and stderr diagnostics.
type darwinSource struct {
	mu      sync.Mutex
	cmd     *exec.Cmd
	stdin   io.WriteCloser
	done    chan struct{}
	running bool
}

// NewSource returns the platform capture source.
func NewSource() Source {
	return &darwinSource{}
}

type helperEvent struct {
	Type       string `json:"type"`
	Code       string `json:"code"`
	Message    string `json:"message"`
	SampleRate int    `json:"sampleRate"`
	Channels   int    `json:"channels"`
}

func (s *darwinSource) Start(ctx context.Context, onPCM func(pcm []byte, level float64)) error {
	if onPCM == nil {
		return &Error{Code: CodeStartFailed, Message: "audio callback is nil"}
	}

	s.mu.Lock()
	if s.running {
		s.mu.Unlock()
		return &Error{Code: CodeStartFailed, Message: "audio capture is already running"}
	}
	helper, err := helperPath()
	if err != nil {
		s.mu.Unlock()
		return err
	}

	cmd := exec.Command(helper)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		s.mu.Unlock()
		return &Error{Code: CodeStartFailed, Message: err.Error()}
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		s.mu.Unlock()
		return &Error{Code: CodeStartFailed, Message: err.Error()}
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		s.mu.Unlock()
		return &Error{Code: CodeStartFailed, Message: err.Error()}
	}
	if err := cmd.Start(); err != nil {
		s.mu.Unlock()
		return &Error{Code: CodeStartFailed, Message: fmt.Sprintf("cannot start %s: %v", helper, err)}
	}

	done := make(chan struct{})
	s.cmd = cmd
	s.stdin = stdin
	s.done = done
	s.running = true
	s.mu.Unlock()

	ready := make(chan error, 1)
	go s.readEvents(stderr, ready)
	go s.readPCM(stdout, onPCM)
	go func() {
		waitErr := cmd.Wait()
		s.mu.Lock()
		if s.cmd == cmd {
			s.cmd = nil
			s.stdin = nil
			s.done = nil
			s.running = false
		}
		s.mu.Unlock()
		close(done)
		if waitErr != nil {
			log.Printf("voicer: audiocap exited: %v", waitErr)
		}
	}()

	// Tie capture lifetime to the caller's context; Stop is idempotent.
	go func() {
		select {
		case <-ctx.Done():
			s.Stop()
		case <-done:
		}
	}()

	select {
	case err := <-ready:
		if err != nil {
			s.Stop()
			return err
		}
		return nil
	case <-ctx.Done():
		s.Stop()
		return ctx.Err()
	case <-done:
		// The process died during startup; readEvents reports the reason.
		select {
		case err := <-ready:
			if err != nil {
				return err
			}
			return nil
		case <-time.After(2 * time.Second):
			return &Error{Code: CodeStartFailed, Message: "audio helper exited before reporting readiness"}
		}
	case <-time.After(15 * time.Second):
		s.Stop()
		return &Error{Code: CodeStartTimeout, Message: "audio helper did not start within 15 seconds"}
	}
}

func (s *darwinSource) Stop() {
	s.mu.Lock()
	cmd := s.cmd
	stdin := s.stdin
	done := s.done
	if cmd == nil || done == nil {
		s.running = false
		s.mu.Unlock()
		return
	}
	s.cmd = nil
	s.stdin = nil
	s.done = nil
	s.running = false
	s.mu.Unlock()

	// Closing stdin is the graceful stop path: the helper sees EOF, stops the
	// stream and exits 0. Signals are only a fallback for a wedged helper.
	if stdin != nil {
		_ = stdin.Close()
	}
	select {
	case <-done:
		return
	case <-time.After(1500 * time.Millisecond):
		log.Printf("voicer: audiocap did not stop on EOF, sending SIGTERM")
	}
	if cmd.Process != nil {
		_ = cmd.Process.Signal(syscall.SIGTERM)
	}
	select {
	case <-done:
	case <-time.After(500 * time.Millisecond):
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		<-done
	}
}

func (s *darwinSource) Devices() ([]Device, error) {
	out, err := runHelper("--list")
	if err != nil {
		return nil, err
	}
	var payload struct {
		Displays []struct {
			ID     uint32 `json:"id"`
			Width  int    `json:"width"`
			Height int    `json:"height"`
		} `json:"displays"`
	}
	if err := json.Unmarshal(out, &payload); err != nil {
		return nil, &Error{Code: CodeStartFailed, Message: fmt.Sprintf("cannot parse helper output: %v", err)}
	}
	devices := make([]Device, 0, len(payload.Displays))
	for _, display := range payload.Displays {
		devices = append(devices, Device{
			ID:   fmt.Sprintf("display:%d", display.ID),
			Name: fmt.Sprintf("System audio (display %d, %dx%d)", display.ID, display.Width, display.Height),
		})
	}
	return devices, nil
}

func (s *darwinSource) readEvents(stderr io.Reader, ready chan<- error) {
	scanner := bufio.NewScanner(stderr)
	scanner.Buffer(make([]byte, 4096), 1<<20)
	signalled := false
	signal := func(err error) {
		if signalled {
			return
		}
		signalled = true
		ready <- err
	}

	for scanner.Scan() {
		line := scanner.Bytes()
		var event helperEvent
		if err := json.Unmarshal(line, &event); err != nil {
			log.Printf("voicer: audiocap: %s", line)
			continue
		}
		switch event.Type {
		case "ready":
			signal(nil)
		case "format":
			log.Printf("voicer: audiocap format: %d Hz, %d channel(s)", event.SampleRate, event.Channels)
		case "error":
			log.Printf("voicer: audiocap error: %s: %s", event.Code, event.Message)
			signal(&Error{Code: event.Code, Message: event.Message})
		case "stopped":
			log.Printf("voicer: audiocap stopped")
		}
	}
	if err := scanner.Err(); err != nil {
		log.Printf("voicer: audiocap stderr: %v", err)
	}
	signal(&Error{Code: CodeStartFailed, Message: "audio helper exited unexpectedly"})
}

func (s *darwinSource) readPCM(stdout io.Reader, onPCM func(pcm []byte, level float64)) {
	reader := bufio.NewReaderSize(stdout, 64*1024)
	for {
		chunk := make([]byte, ChunkBytes)
		if _, err := io.ReadFull(reader, chunk); err != nil {
			if !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
				log.Printf("voicer: audiocap read: %v", err)
			}
			return
		}
		onPCM(chunk, Level(chunk))
	}
}

// CheckScreenRecordingPermission reports whether the app may capture system
// audio. It never prompts.
func CheckScreenRecordingPermission() bool {
	out, _ := runHelper("--probe")
	var probe struct {
		Granted bool `json:"granted"`
	}
	return json.Unmarshal(out, &probe) == nil && probe.Granted
}

// RequestScreenRecordingPermission asks macOS to show the Screen Recording
// prompt. The result reflects the state at request time; macOS often requires
// an app restart before a freshly granted permission is visible.
func RequestScreenRecordingPermission() bool {
	out, _ := runHelper("--request-permission")
	var probe struct {
		Granted bool `json:"granted"`
	}
	return json.Unmarshal(out, &probe) == nil && probe.Granted
}

// OpenScreenRecordingSettings opens the relevant Privacy & Security pane.
func OpenScreenRecordingSettings() error {
	return exec.Command("open", "x-apple.systempreferences:com.apple.preference.security?Privacy_ScreenCapture").Run()
}

func runHelper(args ...string) ([]byte, error) {
	helper, err := helperPath()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	// Output() keeps stdout even when the helper exits non-zero (for example
	// the permission probe exits with code 2 and still prints JSON).
	out, _ := exec.CommandContext(ctx, helper, args...).Output()
	if len(out) == 0 {
		if ctx.Err() != nil {
			return nil, &Error{Code: CodeStartTimeout, Message: "audio helper timed out"}
		}
		return nil, &Error{Code: CodeHelperMissing, Message: fmt.Sprintf("audio helper %s produced no output", helper)}
	}
	return out, nil
}

func helperPath() (string, error) {
	candidates := make([]string, 0, 5)
	if custom := os.Getenv("VOICER_AUDIOCAP"); custom != "" {
		candidates = append(candidates, custom)
	}
	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(exe)
		candidates = append(candidates,
			filepath.Join(dir, helperName),
			filepath.Join(dir, "..", "Resources", helperName),
		)
	}
	if cwd, err := os.Getwd(); err == nil {
		candidates = append(candidates,
			filepath.Join(cwd, "bin", helperName),
			filepath.Join(cwd, "native", "audiocap", helperName),
		)
	}
	for _, candidate := range candidates {
		info, err := os.Stat(candidate)
		if err == nil && !info.IsDir() && info.Mode()&0o111 != 0 {
			return candidate, nil
		}
	}
	return "", &Error{
		Code:    CodeHelperMissing,
		Message: "audio helper not found; run ./native/audiocap/build.sh or rebuild the app",
	}
}
