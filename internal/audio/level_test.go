package audio

import (
	"encoding/binary"
	"math"
	"testing"
)

func TestLevelSilence(t *testing.T) {
	if got := Level(make([]byte, 1024)); got != 0 {
		t.Fatalf("silence level = %v, want 0", got)
	}
	if got := Level(nil); got != 0 {
		t.Fatalf("empty level = %v, want 0", got)
	}
}

func TestLevelFullScale(t *testing.T) {
	pcm := make([]byte, ChunkBytes)
	for i := 0; i < len(pcm)/2; i++ {
		value := int16(math.MaxInt16)
		if i%2 == 0 {
			value = math.MinInt16
		}
		binary.LittleEndian.PutUint16(pcm[i*2:], uint16(value))
	}
	if got := Level(pcm); got < 0.99 {
		t.Fatalf("full-scale level = %v, want >= 0.99", got)
	}
}

func TestLevelSpeechRange(t *testing.T) {
	// A 0.1 amplitude sine is roughly -20 dBFS after RMS, so it should land
	// in the upper half of the meter.
	const amplitude = 0.1
	pcm := make([]byte, ChunkBytes)
	for i := 0; i < len(pcm)/2; i++ {
		value := int16(amplitude * math.Sin(2*math.Pi*440*float64(i)/SampleRate) * 32767)
		binary.LittleEndian.PutUint16(pcm[i*2:], uint16(value))
	}
	got := Level(pcm)
	if got < 0.45 || got > 0.75 {
		t.Fatalf("speech-like level = %v, want 0.45..0.75", got)
	}
}
