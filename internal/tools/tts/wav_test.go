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

func TestHalveWAVRate(t *testing.T) {
	pcm := []byte{0, 0, 100, 0, 200, 0, 0x2c, 0x01} // 0, 100, 200, 300
	in := buildWAV(24000, 1, 16, pcm)
	out, err := HalveWAVRate(in)
	if err != nil {
		t.Fatal(err)
	}
	w, err := parseWAV(out)
	if err != nil || w.rate != 12000 || w.channels != 1 || w.bits != 16 || string(w.data) != string([]byte{50, 0, 250, 0}) {
		t.Fatalf("%+v %v", w, err)
	}
	d1, _ := WAVDuration(in)
	d2, _ := WAVDuration(out)
	if math.Abs(d1-d2) > 1e-9 {
		t.Fatalf("duration %v -> %v", d1, d2)
	}
	if _, err := HalveWAVRate(buildWAV(24000, 2, 16, pcm)); err == nil {
		t.Fatal("stereo accepted")
	}
}
