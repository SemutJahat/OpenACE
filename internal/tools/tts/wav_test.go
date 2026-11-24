package tts

import (
	"math"
	"testing"
)

func testWAV(rate uint32, seconds float64) []byte {
	return buildWAV(rate, 1, 16, make([]byte, int(float64(rate)*seconds)*2))
}

func TestWAVDuration(t *testing.T) {
	d, err := WAVDuration(testWAV(24000, 1))
	if err != nil || math.Abs(d-1.0) > 1e-9 {
		t.Fatalf("%v %v", d, err)
	}
}

func TestWAVDurationTruncatedHeader(t *testing.T) {
	if _, err := WAVDuration(testWAV(24000, 1)[:20]); err == nil {
		t.Fatal("want error")
	}
	if _, err := WAVDuration([]byte("nope")); err == nil {
		t.Fatal("want error")
	}
}

func TestJoinWAV(t *testing.T) {
	out, err := joinWAV([][]byte{testWAV(24000, 1), testWAV(24000, 0.5)})
	if err != nil {
		t.Fatal(err)
	}
	if d, _ := WAVDuration(out); math.Abs(d-1.5) > 1e-9 {
		t.Fatalf("duration %v", d)
	}
	if _, err := joinWAV([][]byte{testWAV(24000, 1), testWAV(16000, 1)}); err == nil {
		t.Fatal("rate mismatch should fail")
	}
}
