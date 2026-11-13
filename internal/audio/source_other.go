//go:build !darwin

package audio

import "context"

type unsupportedSource struct{}

// NewSource returns a capture source for platforms without an implementation.
// Windows support (WASAPI loopback) is planned; until then the UI shows this
// error instead of silently doing nothing.
func NewSource() Source {
	return unsupportedSource{}
}

func (unsupportedSource) Start(context.Context, func([]byte, float64)) error {
	return &Error{Code: CodeStartFailed, Message: "system audio capture is not implemented on this platform yet"}
}

func (unsupportedSource) Stop() {}

func (unsupportedSource) Devices() ([]Device, error) {
	return nil, &Error{Code: CodeStartFailed, Message: "system audio capture is not implemented on this platform yet"}
}

// CheckScreenRecordingPermission is a no-op outside macOS.
func CheckScreenRecordingPermission() bool { return false }

// RequestScreenRecordingPermission is a no-op outside macOS.
func RequestScreenRecordingPermission() bool { return false }

// OpenScreenRecordingSettings is a no-op outside macOS.
func OpenScreenRecordingSettings() error { return nil }
