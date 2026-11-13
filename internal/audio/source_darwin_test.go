//go:build darwin

package audio

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"testing"
	"time"
)

// TestSourceIntegration exercises the real ScreenCaptureKit helper. It needs
// Screen Recording permission and audible system output, so it only runs when
// explicitly enabled:
//
//	VOICER_AUDIO_TEST=1 go test ./internal/audio -run Integration -v
func TestSourceIntegration(t *testing.T) {
	if os.Getenv("VOICER_AUDIO_TEST") != "1" {
		t.Skip("set VOICER_AUDIO_TEST=1 to run the ScreenCaptureKit integration test")
	}

	_, file, _, _ := runtime.Caller(0)
	helper := filepath.Join(filepath.Dir(file), "..", "..", "bin", "audiocap")
	if _, err := os.Stat(helper); err != nil {
		t.Fatalf("helper not built at %s: %v", helper, err)
	}
	t.Setenv("VOICER_AUDIOCAP", helper)

	source := NewSource()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	var bytesRead atomic.Int64
	var peak atomic.Uint64
	start := time.Now()
	if err := source.Start(ctx, func(pcm []byte, level float64) {
		bytesRead.Add(int64(len(pcm)))
		if level > 0 {
			// Store the float bits to keep the callback lock-free.
			peak.Store(math.Float64bits(level))
		}
	}); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer source.Stop()

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && bytesRead.Load() < int64(ChunkBytes*10) {
		time.Sleep(50 * time.Millisecond)
	}

	if got := bytesRead.Load(); got < int64(ChunkBytes*10) {
		t.Fatalf("received %d bytes in %v, want at least %d", got, time.Since(start), ChunkBytes*10)
	}
	t.Logf("captured %d bytes in %v, peak level %.3f", bytesRead.Load(), time.Since(start), math.Float64frombits(peak.Load()))

	if !CheckScreenRecordingPermission() {
		t.Fatalf("permission probe returned false")
	}

	devices, err := source.Devices()
	if err != nil {
		t.Fatalf("Devices: %v", err)
	}
	if len(devices) == 0 {
		t.Fatalf("no capture devices")
	}
}
