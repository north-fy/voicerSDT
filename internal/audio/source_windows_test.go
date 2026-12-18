package audio

import (
	"bytes"
	"context"
	"os"
	"testing"
	"time"
)

func TestLoopbackPackets(t *testing.T) {
	var buf pcmBuffer
	data := bytes.Repeat([]byte{1, 2}, ChunkBytes/2)
	buf.appendPacket(data[:20], 20)
	clear(data[:20])
	buf.appendPacket(nil, ChunkBytes-20)
	buf.appendPacket(data[20:], ChunkBytes-20)
	var chunks [][]byte
	send := func(b []byte, _ float64) { chunks = append(chunks, b) }
	buf.flush(send)
	if len(chunks) != 1 || chunks[0][0] != 1 || chunks[0][20] != 0 {
		t.Fatal("borrowed or silent packet corrupted")
	}
	buf.appendPacket(nil, 20)
	buf.flush(send)
	if len(chunks) != 2 || len(buf) != 0 || chunks[1][0] != 1 || chunks[1][ChunkBytes-1] != 0 {
		t.Fatal("incorrect chunk boundary")
	}
}
func TestLoopbackStartStop(t *testing.T) {
	if os.Getenv("VOICER_WASAPI_TEST") != "1" {
		t.Skip("requires a Windows output device")
	}
	s := NewSource()
	for range 2 {
		if err := s.Start(context.Background(), func([]byte, float64) {}); err != nil {
			t.Fatal(err)
		}
		s.Stop()
		s.Stop()
	}
}

func TestLoopbackStream(t *testing.T) {
	if os.Getenv("VOICER_WASAPI_STREAM_TEST") != "1" {
		t.Skip("requires active playback")
	}
	got := make(chan int, 1)
	s := NewSource()
	if err := s.Start(context.Background(), func(p []byte, _ float64) {
		select {
		case got <- len(p):
		default:
		}
	}); err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	select {
	case n := <-got:
		if n != ChunkBytes {
			t.Fatalf("got %d bytes", n)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no loopback audio")
	}
}
