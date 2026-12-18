package stt

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/north/voicer/internal/audio"
)

func TestAITunnelPhrases(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test" || r.FormValue("model") != "nova-3" || r.FormValue("language") != "ru" {
			t.Error("wrong transcription settings")
		}
		f, _, err := r.FormFile("file")
		if err != nil {
			t.Error(err)
			return
		}
		defer func() {
			if err := f.Close(); err != nil {
				t.Error(err)
			}
		}()
		b, err := io.ReadAll(f)
		if err != nil || len(b) != 44+2*audio.ChunkBytes || string(b[:4]) != "RIFF" || binary.LittleEndian.Uint32(b[24:]) != 16000 || binary.LittleEndian.Uint32(b[40:]) != 2*audio.ChunkBytes {
			t.Errorf("invalid WAV: %d bytes", len(b))
		}
		_, _ = fmt.Fprint(w, `{"text":"тест"}`)
	}))
	defer server.Close()
	tr := NewAITunnel("test", "ru")
	tr.endpoint = server.URL
	events := make(chan Event, 2)
	if err := tr.Start(context.Background(), func(ev Event) { events <- ev }, func(Status) {}); err != nil {
		t.Fatal(err)
	}
	defer tr.Close()
	for range 2 {
		tr.Write(make([]byte, audio.ChunkBytes))
		p := make([]byte, audio.ChunkBytes)
		for i := 1; i < len(p); i += 2 {
			p[i] = 30
		}
		tr.Write(p)
		select {
		case ev := <-events:
			if ev.Text != "тест" || !ev.Final {
				t.Fatal(ev)
			}
		case <-time.After(4 * time.Second):
			t.Fatal("missing final")
		}
	}
}

func TestPreviewAndFlush(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, `{"text":"вопрос"}`)
	}))
	defer server.Close()
	tr := NewAITunnel("test", "ru")
	tr.endpoint = server.URL
	events := make(chan Event, 4)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := tr.Start(ctx, func(ev Event) { events <- ev }, func(Status) {}); err != nil {
		t.Fatal(err)
	}
	defer tr.Close()
	p := make([]byte, audio.ChunkBytes)
	for i := 1; i < len(p); i += 2 {
		p[i] = 32
	}
	for range 10 {
		tr.Write(p)
	}
	select {
	case ev := <-events:
		if ev.Final || ev.Text != "вопрос" {
			t.Fatalf("expected preview, got %+v", ev)
		}
	case <-ctx.Done():
		t.Fatal("no preview")
	}
	tr.Write(p)
	if err := tr.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case ev := <-events:
		if !ev.Final || ev.Text != "вопрос" {
			t.Fatal(ev)
		}
	default:
		t.Fatal("flush returned before final transcript")
	}
}
