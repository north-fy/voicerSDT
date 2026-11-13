// Package audio captures system audio and exposes it as a byte stream.
//
// The contract is identical on every platform: 16 kHz, mono, signed 16-bit
// little-endian PCM. STT and the rest of the app never see platform details.
package audio

import (
	"context"
	"encoding/binary"
	"fmt"
	"math"
)

const (
	// SampleRate is the sample rate of the PCM stream.
	SampleRate = 16000
	// Channels is the number of channels in the PCM stream.
	Channels = 1
	// BytesPerSample is the size of one s16le sample.
	BytesPerSample = 2
	// ChunkBytes is the amount of PCM handed to callbacks (100 ms).
	ChunkBytes = SampleRate / 10 * BytesPerSample
)

// Device is a capture target. On macOS each display represents the system
// audio mix; on Windows it will be the default output device.
type Device struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Source captures system audio.
type Source interface {
	// Start launches capture and blocks until audio is flowing. The callback is
	// invoked with owned PCM chunks and a normalized 0..1 level. It runs on an
	// internal goroutine and must not block for long.
	Start(ctx context.Context, onPCM func(pcm []byte, level float64)) error
	// Stop halts capture and releases the helper process.
	Stop()
	// Devices lists capture targets.
	Devices() ([]Device, error)
}

// Error is a structured capture failure that the UI can present.
type Error struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *Error) Error() string {
	if e.Code == "" {
		return e.Message
	}
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

const (
	// CodePermissionDenied means Screen Recording permission is missing.
	CodePermissionDenied = "screen_recording_denied"
	// CodeNoDisplay means no display is available for system audio capture.
	CodeNoDisplay = "no_display"
	// CodeHelperMissing means the audiocap helper was not found next to the app.
	CodeHelperMissing = "audio_helper_missing"
	// CodeStartFailed is a generic capture startup failure.
	CodeStartFailed = "audio_start_failed"
	// CodeStartTimeout means the helper did not report readiness in time.
	CodeStartTimeout = "audio_start_timeout"
)

// Level converts s16le PCM into a normalized 0..1 loudness value on a -60 dBFS
// scale. Silence maps to 0, normal speech lands around 0.4-0.7.
func Level(pcm []byte) float64 {
	samples := len(pcm) / BytesPerSample
	if samples == 0 {
		return 0
	}
	var sum float64
	for i := 0; i < samples; i++ {
		raw := int16(binary.LittleEndian.Uint16(pcm[i*BytesPerSample:]))
		value := float64(raw) / 32768.0
		sum += value * value
	}
	rms := math.Sqrt(sum / float64(samples))
	if rms <= 1e-5 {
		return 0
	}
	db := 20 * math.Log10(rms)
	level := (db + 60) / 60
	if level < 0 {
		return 0
	}
	if level > 1 {
		return 1
	}
	return level
}
