package audio

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os/exec"
	"runtime"
	"sync"
	"time"
	"unsafe"

	"github.com/go-ole/go-ole"
	"github.com/moutend/go-wca/pkg/wca"
)

type loopback struct {
	mu     sync.Mutex
	cancel context.CancelFunc
	done   chan struct{}
}

func NewSource() Source { return &loopback{} }
func (*loopback) Devices() ([]Device, error) {
	return []Device{{ID: "default", Name: "Устройство воспроизведения по умолчанию"}}, nil
}

// Windows loopback uses a render endpoint, without screen or microphone access.
func CheckScreenRecordingPermission() bool   { return true }
func RequestScreenRecordingPermission() bool { return true }
func OpenScreenRecordingSettings() error     { return exec.Command("control.exe", "mmsys.cpl").Run() }

func (s *loopback) Start(parent context.Context, send func([]byte, float64)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cancel != nil {
		return errors.New("захват звука уже запущен")
	}
	ctx, cancel := context.WithCancel(parent)
	ready := make(chan error, 1)
	done := make(chan struct{})
	go func() {
		defer close(done)
		// COM interfaces and their release operations belong to one OS thread.
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		err := ole.CoInitializeEx(0, ole.COINIT_MULTITHREADED)
		var status *ole.OleError
		if err != nil && !(errors.As(err, &status) && status.Code() == 1) {
			ready <- err
			return
		}
		defer ole.CoUninitialize()
		started := false
		for ctx.Err() == nil {
			err = recordEndpoint(ctx, func() {
				if !started {
					started = true
					ready <- nil
				}
			}, send)
			if !started {
				ready <- err
				return
			}
			if ctx.Err() != nil {
				return
			}
			log.Printf("voicer: WASAPI device unavailable, retrying: %v", err)
			send(make([]byte, ChunkBytes), 0)
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Second):
			}
		}
	}()
	select {
	case err := <-ready:
		if err == nil {
			s.cancel = cancel
			s.done = done
			return nil
		}
		cancel()
		return &Error{Code: CodeStartFailed, Message: fmt.Sprintf("Не удалось открыть WASAPI. Проверь устройство вывода в настройках звука Windows: %v", err)}
	case <-ctx.Done():
		cancel()
		return ctx.Err()
	case <-time.After(8 * time.Second):
		cancel()
		return &Error{Code: CodeStartTimeout, Message: "Устройство вывода Windows не отвечает"}
	}
}

func (s *loopback) Stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cancel != nil {
		s.cancel()
		<-s.done
		s.cancel = nil
		s.done = nil
	}
}

func recordEndpoint(ctx context.Context, ready func(), send func([]byte, float64)) error {
	var devices *wca.IMMDeviceEnumerator
	if err := wca.CoCreateInstance(wca.CLSID_MMDeviceEnumerator, 0, wca.CLSCTX_ALL, wca.IID_IMMDeviceEnumerator, &devices); err != nil {
		return err
	}
	defer devices.Release()
	var device *wca.IMMDevice
	if err := devices.GetDefaultAudioEndpoint(wca.ERender, wca.EConsole, &device); err != nil {
		return fmt.Errorf("default endpoint: %w", err)
	}
	defer device.Release()
	var client *wca.IAudioClient
	if err := device.Activate(wca.IID_IAudioClient, wca.CLSCTX_ALL, nil, &client); err != nil {
		return err
	}
	defer client.Release()
	// Use the shared audio engine's resampler and channel mixer.
	format := wca.WAVEFORMATEX{WFormatTag: wca.WAVE_FORMAT_PCM, NChannels: Channels, NSamplesPerSec: SampleRate, NAvgBytesPerSec: SampleRate * BytesPerSample, NBlockAlign: BytesPerSample, WBitsPerSample: 16}
	const flags = wca.AUDCLNT_STREAMFLAGS_LOOPBACK | wca.AUDCLNT_STREAMFLAGS_AUTOCONVERTPCM | wca.AUDCLNT_STREAMFLAGS_SRC_DEFAULT_QUALITY
	if err := client.Initialize(wca.AUDCLNT_SHAREMODE_SHARED, flags, 1000000, 0, &format, nil); err != nil {
		return fmt.Errorf("initialize: %w", err)
	}
	var capture *wca.IAudioCaptureClient
	if err := client.GetService(wca.IID_IAudioCaptureClient, &capture); err != nil {
		return err
	}
	defer capture.Release()
	if err := client.Start(); err != nil {
		return err
	}
	defer func() { _ = client.Stop() }()
	ready()
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	var buf pcmBuffer
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-tick.C:
		}
		for ctx.Err() == nil {
			var n uint32
			if err := capture.GetNextPacketSize(&n); err != nil {
				return err
			}
			if n == 0 {
				break
			}
			var data *byte
			var frames, flags uint32
			if err := capture.GetBuffer(&data, &frames, &flags, nil, nil); err != nil {
				return err
			}
			size := int(frames) * BytesPerSample
			var packet []byte
			if flags&wca.AUDCLNT_BUFFERFLAGS_SILENT == 0 && data != nil {
				packet = unsafe.Slice(data, size)
			}
			// Copy the borrowed packet before releasing it or calling application code.
			buf.appendPacket(packet, size)
			if err := capture.ReleaseBuffer(frames); err != nil {
				return err
			}
			buf.flush(send)
		}
	}
}

type pcmBuffer []byte

func (b *pcmBuffer) appendPacket(packet []byte, size int) {
	if packet == nil {
		*b = append(*b, make([]byte, size)...)
	} else {
		*b = append(*b, packet...)
	}
}

func (b *pcmBuffer) flush(send func([]byte, float64)) {
	for len(*b) >= ChunkBytes {
		chunk := (*b)[:ChunkBytes:ChunkBytes]
		*b = (*b)[ChunkBytes:]
		send(chunk, Level(chunk))
	}
}
