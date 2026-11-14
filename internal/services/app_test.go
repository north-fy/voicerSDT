package services

import (
	"context"
	"fmt"
	"testing"

	"github.com/north/voicer/internal/stt"
)

type fakeTranscriber struct {
	writes int
	closed bool
}

func (f *fakeTranscriber) Start(context.Context, func(stt.Event), func(stt.Status)) error {
	return nil
}

func (f *fakeTranscriber) Write([]byte) { f.writes++ }

func (f *fakeTranscriber) Close() { f.closed = true }

func listeningService() (*AppService, *fakeTranscriber) {
	s := NewAppService()
	fake := &fakeTranscriber{}
	s.listening = true
	s.listenID = 1
	s.transcriber = fake
	return s, fake
}

func TestTranscriptCache(t *testing.T) {
	s, _ := listeningService()

	s.handleTranscriptEvent(1, stt.Event{Text: "  привет  ", Final: false})
	if got := s.Interim(); got != "привет" {
		t.Fatalf("interim = %q, want %q", got, "привет")
	}

	s.handleTranscriptEvent(1, stt.Event{Text: " привет, мир ", Final: true})
	if got := s.Interim(); got != "" {
		t.Fatalf("interim after final = %q, want empty", got)
	}

	entries := s.Transcript()
	if len(entries) != 1 || entries[0].Text != "привет, мир" {
		t.Fatalf("transcript = %+v, want one entry with the final text", entries)
	}
	if entries[0].TS == 0 {
		t.Fatal("final entry has no timestamp")
	}

	// Events from an older listening session are ignored.
	s.handleTranscriptEvent(2, stt.Event{Text: "чужое", Final: true})
	if got := len(s.Transcript()); got != 1 {
		t.Fatalf("stale event changed the transcript: %d entries", got)
	}
}

func TestTranscriptLimit(t *testing.T) {
	s, _ := listeningService()
	for i := 0; i < transcriptLimit+10; i++ {
		s.handleTranscriptEvent(1, stt.Event{Text: fmt.Sprintf("final-%d", i), Final: true})
	}
	entries := s.Transcript()
	if len(entries) != transcriptLimit {
		t.Fatalf("transcript length = %d, want %d", len(entries), transcriptLimit)
	}
	if entries[0].Text != "final-10" {
		t.Fatalf("oldest entry = %q, want final-10", entries[0].Text)
	}
}

func TestHandlePCMFeedsTranscriber(t *testing.T) {
	s, fake := listeningService()
	s.handlePCM(1, make([]byte, 3200), 0.4)
	if fake.writes != 1 {
		t.Fatalf("transcriber writes = %d, want 1", fake.writes)
	}

	// PCM from a stale session must not reach the fresh stream.
	s.handlePCM(2, make([]byte, 3200), 0.4)
	if fake.writes != 1 {
		t.Fatalf("stale PCM reached the transcriber: %d writes", fake.writes)
	}
}

func TestStopListeningClosesTranscriber(t *testing.T) {
	s, fake := listeningService()
	s.interim = "недоговорённое"

	if got := s.StopListening(); got != "idle" {
		t.Fatalf("state after stop = %q, want idle", got)
	}
	if !fake.closed {
		t.Fatal("transcriber was not closed")
	}
	if s.transcriber != nil {
		t.Fatal("transcriber reference was not cleared")
	}
	if got := s.Interim(); got != "" {
		t.Fatalf("interim after stop = %q, want empty", got)
	}
	if got := s.STTStatus(); got.State != "" {
		t.Fatalf("stt state after stop = %q, want empty", got.State)
	}
}

func TestMissingDeepgramKeyIsReported(t *testing.T) {
	t.Setenv("DEEPGRAM_API_KEY", "  ")
	s, _ := listeningService()

	s.startTranscription(context.Background(), 1)

	status := s.STTStatus()
	if status.State != stt.StatusUnavailable {
		t.Fatalf("stt state = %q, want %q", status.State, stt.StatusUnavailable)
	}
	last := s.LastError()
	if last == nil || last.Code != stt.CodeKeyMissing {
		t.Fatalf("last error = %+v, want code %q", last, stt.CodeKeyMissing)
	}
	if last.Action != "deepgram_key" {
		t.Fatalf("action = %q, want deepgram_key", last.Action)
	}
	// Capture must remain active: the level meter still works without STT.
	if !s.CaptureActive() {
		t.Fatal("capture stopped because the STT key is missing")
	}
}

func TestSTTStartErrorIsReported(t *testing.T) {
	s, _ := listeningService()
	s.handleSTTStartError(1, &stt.Error{Code: stt.CodeAuthFailed, Message: "bad key"})

	last := s.LastError()
	if last == nil || last.Code != stt.CodeAuthFailed || last.Action != "deepgram_key" {
		t.Fatalf("last error = %+v, want auth failure with key action", last)
	}
	if got := s.STTStatus().State; got != stt.StatusUnavailable {
		t.Fatalf("stt state = %q, want %q", got, stt.StatusUnavailable)
	}

	// Errors from an old session are ignored.
	s.handleSTTStartError(2, &stt.Error{Code: stt.CodeConnectFailed, Message: "late"})
	if got := s.LastError().Code; got != stt.CodeAuthFailed {
		t.Fatalf("stale error replaced the last error: %q", got)
	}
}
