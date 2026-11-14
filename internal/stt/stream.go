// Package stt turns the PCM audio stream into text.
//
// The app feeds 16 kHz mono s16le chunks into a Transcriber and receives
// partial and final utterances back. Deepgram is the first implementation;
// the interface keeps the UI and the service layer provider-agnostic.
package stt

import (
	"context"
	"fmt"
)

// Event is one transcript update from the provider.
type Event struct {
	// Text is the utterance text. Partial events carry the in-flight variant.
	Text string
	// Final is true when the provider will not revise this utterance anymore.
	Final bool
	// Start and Duration are offsets in seconds from the beginning of the
	// audio stream (Deepgram reports them per request).
	Start    float64
	Duration float64
}

// Status describes the transcription connection lifecycle.
type Status struct {
	// State is one of the Status* constants.
	State string
	// Message is a human-readable detail for the UI.
	Message string
}

const (
	// StatusConnecting means the WebSocket handshake is in flight.
	StatusConnecting = "connecting"
	// StatusConnected means audio is being transcribed.
	StatusConnected = "connected"
	// StatusReconnecting means the stream broke and is being re-established.
	StatusReconnecting = "reconnecting"
	// StatusStopped means transcription finished normally.
	StatusStopped = "stopped"
	// StatusUnavailable means transcription cannot run (missing key, fatal error).
	StatusUnavailable = "unavailable"
	// StatusError means the provider reported a recoverable runtime error.
	StatusError = "error"
)

// Transcriber converts PCM audio into transcript events.
type Transcriber interface {
	// Start connects to the provider and returns once the stream is ready.
	// Events and statuses are delivered on internal goroutines; callbacks must
	// not block. Start returns an *Error with a stable Code on failure.
	Start(ctx context.Context, onEvent func(Event), onStatus func(Status)) error
	// Write queues one PCM chunk. It never blocks: when the queue is full the
	// oldest audio is dropped so transcription stays close to real time.
	Write(pcm []byte)
	// Close stops the stream and releases the connection.
	Close()
}

// Error is a structured transcription failure the UI can present.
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
	// CodeKeyMissing means no provider API key is configured.
	CodeKeyMissing = "stt_key_missing"
	// CodeAuthFailed means the provider rejected the API key.
	CodeAuthFailed = "stt_auth_failed"
	// CodeConnectFailed means the initial connection could not be established.
	CodeConnectFailed = "stt_connect_failed"
	// CodeStreamFailed means the stream broke after it had started.
	CodeStreamFailed = "stt_stream_failed"
)
