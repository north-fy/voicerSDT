package stt

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func wsEndpoint(srv *httptest.Server) string {
	return "ws" + strings.TrimPrefix(srv.URL, "http")
}

func newTestDeepgram(endpoint string) *Deepgram {
	d := NewDeepgram("test-key")
	d.endpoint = endpoint
	d.backoffBase = 10 * time.Millisecond
	d.backoffMax = 50 * time.Millisecond
	d.keepAlive = 5 * time.Second
	return d
}

func waitEvent(t *testing.T, ch <-chan Event, final bool) Event {
	t.Helper()
	timeout := time.After(5 * time.Second)
	for {
		select {
		case ev := <-ch:
			if ev.Final == final {
				return ev
			}
		case <-timeout:
			t.Fatalf("timed out waiting for final=%v event", final)
		}
	}
}

func waitStatus(t *testing.T, ch <-chan Status, state string) Status {
	t.Helper()
	timeout := time.After(5 * time.Second)
	for {
		select {
		case st := <-ch:
			if st.State == state {
				return st
			}
		case <-timeout:
			t.Fatalf("timed out waiting for status %q", state)
		}
	}
}

func TestDeepgramStreamsPartialAndFinal(t *testing.T) {
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	queries := make(chan url.Values, 1)
	auths := make(chan string, 1)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		queries <- r.URL.Query()
		auths <- r.Header.Get("Authorization")
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()

		// Wait for the writer to send audio before answering.
		if _, _, err := conn.ReadMessage(); err != nil {
			return
		}
		_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"type":"Results","is_final":false,"channel":{"alternatives":[{"transcript":"привет"}]}}`))
		_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"type":"Results","is_final":true,"start":0.2,"duration":1.4,"channel":{"alternatives":[{"transcript":"привет мир"}]}}`))

		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	}))
	defer srv.Close()

	d := newTestDeepgram(wsEndpoint(srv))
	events := make(chan Event, 16)
	statuses := make(chan Status, 16)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	if err := d.Start(ctx, func(ev Event) { events <- ev }, func(st Status) { statuses <- st }); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer d.Close()

	waitStatus(t, statuses, StatusConnecting)
	waitStatus(t, statuses, StatusConnected)

	// The writer needs audio before the server answers.
	for i := 0; i < 3; i++ {
		d.Write(make([]byte, 3200))
		time.Sleep(10 * time.Millisecond)
	}

	partial := waitEvent(t, events, false)
	if partial.Text != "привет" {
		t.Fatalf("partial text = %q, want %q", partial.Text, "привет")
	}

	final := waitEvent(t, events, true)
	if final.Text != "привет мир" {
		t.Fatalf("final text = %q, want %q", final.Text, "привет мир")
	}
	if final.Start != 0.2 || final.Duration != 1.4 {
		t.Fatalf("final timing = %v..%v, want 0.2..1.6", final.Start, final.Duration)
	}

	select {
	case query := <-queries:
		want := map[string]string{
			"encoding":         "linear16",
			"sample_rate":      "16000",
			"channels":         "1",
			"model":            "nova-3",
			"language":         "ru",
			"interim_results":  "true",
			"smart_format":     "true",
			"endpointing":      "300",
			"utterance_end_ms": "1000",
		}
		for key, value := range want {
			if got := query.Get(key); got != value {
				t.Errorf("query %s = %q, want %q", key, got, value)
			}
		}
	case <-time.After(time.Second):
		t.Fatal("server did not receive a connection")
	}

	select {
	case auth := <-auths:
		if auth != "Token test-key" {
			t.Errorf("Authorization = %q, want %q", auth, "Token test-key")
		}
	case <-time.After(time.Second):
		t.Fatal("server did not receive an Authorization header")
	}
}

func TestDeepgramMissingKey(t *testing.T) {
	d := NewDeepgram("   ")
	err := d.Start(context.Background(), nil, nil)
	if err == nil {
		t.Fatal("Start returned nil, want an error")
	}
	var sttErr *Error
	if !errors.As(err, &sttErr) {
		t.Fatalf("error %T is not *stt.Error", err)
	}
	if sttErr.Code != CodeKeyMissing {
		t.Fatalf("code = %q, want %q", sttErr.Code, CodeKeyMissing)
	}
}

func TestDeepgramAuthFailed(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "invalid credentials", http.StatusUnauthorized)
	}))
	defer srv.Close()

	d := newTestDeepgram(wsEndpoint(srv))
	err := d.Start(context.Background(), nil, nil)
	if err == nil {
		t.Fatal("Start returned nil, want an error")
	}
	var sttErr *Error
	if !errors.As(err, &sttErr) {
		t.Fatalf("error %T is not *stt.Error", err)
	}
	if sttErr.Code != CodeAuthFailed {
		t.Fatalf("code = %q, want %q", sttErr.Code, CodeAuthFailed)
	}
}

func TestDeepgramReconnectsAfterDrop(t *testing.T) {
	var connections atomic.Int32
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	secondConnection := make(chan *websocket.Conn, 1)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		switch connections.Add(1) {
		case 1:
			// First connection: deliver one partial, then drop.
			if _, _, err := conn.ReadMessage(); err != nil {
				_ = conn.Close()
				return
			}
			_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"type":"Results","is_final":false,"channel":{"alternatives":[{"transcript":"первый"}]}}`))
			time.Sleep(20 * time.Millisecond)
			_ = conn.Close()
		default:
			secondConnection <- conn
			if _, _, err := conn.ReadMessage(); err != nil {
				_ = conn.Close()
				return
			}
			_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"type":"Results","is_final":true,"channel":{"alternatives":[{"transcript":"второй"}]}}`))
			for {
				if _, _, err := conn.ReadMessage(); err != nil {
					_ = conn.Close()
					return
				}
			}
		}
	}))
	defer srv.Close()

	d := newTestDeepgram(wsEndpoint(srv))
	events := make(chan Event, 16)
	statuses := make(chan Status, 32)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	if err := d.Start(ctx, func(ev Event) { events <- ev }, func(st Status) { statuses <- st }); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer d.Close()

	waitStatus(t, statuses, StatusConnected)

	go func() {
		for i := 0; i < 200; i++ {
			d.Write(make([]byte, 3200))
			time.Sleep(10 * time.Millisecond)
		}
	}()

	waitStatus(t, statuses, StatusReconnecting)
	waitStatus(t, statuses, StatusConnected)

	// The server only answers on the second connection, so this event proves
	// that audio flows again after the reconnect.
	final := waitEvent(t, events, true)
	if final.Text != "второй" {
		t.Fatalf("final text = %q, want %q", final.Text, "второй")
	}
	if got := connections.Load(); got < 2 {
		t.Fatalf("connections = %d, want at least 2", got)
	}

	select {
	case conn := <-secondConnection:
		_ = conn.Close()
	default:
	}
}

func TestDeepgramWriteDropsOldestWhenFull(t *testing.T) {
	d := NewDeepgram("test-key")
	// Simulate an active session without a network connection.
	d.mu.Lock()
	d.started = true
	d.mu.Unlock()

	for i := 0; i < audioQueueSize+8; i++ {
		pcm := make([]byte, 4)
		pcm[0] = byte(i)
		d.Write(pcm)
	}
	if got := len(d.audio); got != audioQueueSize {
		t.Fatalf("queue length = %d, want %d", got, audioQueueSize)
	}
	// The oldest chunks were dropped: the queue must start after chunk 0.
	oldest := <-d.audio
	if oldest[0] != 8 {
		t.Fatalf("oldest chunk marker = %d, want 8", oldest[0])
	}
}

func TestDeepgramIgnoresUtteranceEnd(t *testing.T) {
	d := NewDeepgram("test-key")
	var events []Event
	d.onEvent = func(ev Event) { events = append(events, ev) }

	// UtteranceEnd carries an array of channel indices in "channel"; it must not
	// break parsing of the following Results message.
	d.handleMessage([]byte(`{"type":"UtteranceEnd","channel":[0,1],"last_word_end":1.2}`))
	d.handleMessage([]byte(`{"type":"Results","is_final":true,"channel":{"alternatives":[{"transcript":"готово"}]}}`))

	if len(events) != 1 || events[0].Text != "готово" {
		t.Fatalf("events = %+v, want one final %q", events, "готово")
	}
	if !events[0].Final {
		t.Fatal("UtteranceEnd/Results event is not final")
	}
}

// TestDeepgramLive checks the real Deepgram service with a speech sample.
// It is skipped unless explicitly enabled. Language defaults to "ru"; the
// expectation is any of VOICER_STT_EXPECT substrings (comma-separated):
//
//	VOICER_DEEPGRAM_LIVE=1 DEEPGRAM_API_KEY=... \
//	VOICER_STT_SAMPLE=/path/to/speech.wav \
//	VOICER_STT_EXPECT="тест,транскрипц" go test ./internal/stt -run Live -v
func TestDeepgramLive(t *testing.T) {
	if os.Getenv("VOICER_DEEPGRAM_LIVE") != "1" {
		t.Skip("set VOICER_DEEPGRAM_LIVE=1 to run the live Deepgram test")
	}
	key := strings.TrimSpace(os.Getenv("DEEPGRAM_API_KEY"))
	if key == "" {
		t.Fatal("DEEPGRAM_API_KEY is required for the live test")
	}
	samplePath := strings.TrimSpace(os.Getenv("VOICER_STT_SAMPLE"))
	if samplePath == "" {
		t.Fatal("VOICER_STT_SAMPLE must point to a 16 kHz mono s16le WAV file")
	}
	language := strings.TrimSpace(os.Getenv("VOICER_STT_LANGUAGE"))
	if language == "" {
		language = defaultLanguage
	}
	expect := splitExpectations(envOrTest("VOICER_STT_EXPECT", "voicer,transcription"))

	pcm, err := readWAVPCM(samplePath)
	if err != nil {
		t.Fatalf("read sample: %v", err)
	}
	// A trailing second of silence lets Deepgram endpoint the last utterance.
	pcm = append(pcm, make([]byte, SampleSilenceBytes)...)

	d := NewDeepgram(key, WithLanguage(language))
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	events := make(chan Event, 128)
	statuses := make(chan Status, 32)
	if err := d.Start(ctx,
		func(ev Event) { events <- ev },
		func(st Status) { statuses <- st },
	); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer d.Close()

	go func() {
		const chunkBytes = 3200 // 100 ms
		for offset := 0; offset < len(pcm); offset += chunkBytes {
			end := offset + chunkBytes
			if end > len(pcm) {
				end = len(pcm)
			}
			d.Write(pcm[offset:end])
			time.Sleep(40 * time.Millisecond) // faster than real time
		}
	}()

	var partials []string
	var finals []string
	deadline := time.After(40 * time.Second)
	for {
		select {
		case ev := <-events:
			if ev.Final {
				finals = append(finals, ev.Text)
				joined := strings.ToLower(strings.Join(finals, " "))
				if containsAny(joined, expect) {
					t.Logf("language=%s partials=%d finals=%d text=%q",
						language, len(partials), len(finals), strings.Join(finals, " "))
					return
				}
			} else {
				partials = append(partials, ev.Text)
			}
		case st := <-statuses:
			switch st.State {
			case StatusError, StatusUnavailable:
				t.Fatalf("stream failed: %s: %s", st.State, st.Message)
			}
		case <-deadline:
			t.Fatalf("no matching final transcript; want one of %q; finals=%q partials=%q",
				expect, finals, partials)
		}
	}
}

const SampleSilenceBytes = 16000 * 2

func TestDeepgramDefaultsAndOverrides(t *testing.T) {
	d := NewDeepgram("key")
	u, err := url.Parse(d.listenURL())
	if err != nil {
		t.Fatalf("parse listen URL: %v", err)
	}
	q := u.Query()
	if got := q.Get("language"); got != "ru" {
		t.Fatalf("default language = %q, want ru", got)
	}
	if got := q.Get("model"); got != "nova-3" {
		t.Fatalf("default model = %q, want nova-3", got)
	}

	custom := NewDeepgram("key", WithLanguage("multi"), WithModel("nova-3-general"))
	u, err = url.Parse(custom.listenURL())
	if err != nil {
		t.Fatalf("parse listen URL: %v", err)
	}
	q = u.Query()
	if got := q.Get("language"); got != "multi" {
		t.Fatalf("custom language = %q, want multi", got)
	}
	if got := q.Get("model"); got != "nova-3-general" {
		t.Fatalf("custom model = %q, want nova-3-general", got)
	}
}

func splitExpectations(raw string) []string {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if trimmed := strings.ToLower(strings.TrimSpace(part)); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func containsAny(text string, needles []string) bool {
	for _, needle := range needles {
		if strings.Contains(text, needle) {
			return true
		}
	}
	return false
}

func envOrTest(name, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(name)); value != "" {
		return value
	}
	return fallback
}

func readWAVPCM(path string) ([]byte, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(raw) < 12 || string(raw[0:4]) != "RIFF" || string(raw[8:12]) != "WAVE" {
		return nil, fmt.Errorf("%s is not a RIFF/WAVE file", path)
	}
	for offset := 12; offset+8 <= len(raw); {
		id := string(raw[offset : offset+4])
		size := int(binary.LittleEndian.Uint32(raw[offset+4 : offset+8]))
		dataStart := offset + 8
		dataEnd := dataStart + size
		if dataEnd > len(raw) {
			dataEnd = len(raw)
		}
		if id == "data" {
			return raw[dataStart:dataEnd], nil
		}
		offset = dataEnd + size%2
	}
	return nil, fmt.Errorf("%s has no data chunk", path)
}
