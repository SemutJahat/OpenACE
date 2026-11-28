package tts

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
)

// wavInfo is a parsed PCM WAV: its format and where its samples are.
type wavInfo struct {
	rate     uint32
	channels uint16
	bits     uint16
	data     []byte
}

var errBadWAV = errors.New("invalid WAV")

func parseWAV(b []byte) (wavInfo, error) {
	if len(b) < 12 || string(b[0:4]) != "RIFF" || string(b[8:12]) != "WAVE" {
		return wavInfo{}, errBadWAV
	}
	var w wavInfo
	haveFmt := false
	pos := 12
	for pos+8 <= len(b) {
		id := string(b[pos : pos+4])
		size := int(binary.LittleEndian.Uint32(b[pos+4 : pos+8]))
		body := pos + 8
		end := body + size
		if size < 0 || end > len(b) {
			end = len(b) // streamed or truncated: take what is there
		}
		switch id {
		case "fmt ":
			if end-body < 16 {
				return wavInfo{}, errBadWAV
			}
			w.channels = binary.LittleEndian.Uint16(b[body+2:])
			w.rate = binary.LittleEndian.Uint32(b[body+4:])
			w.bits = binary.LittleEndian.Uint16(b[body+14:])
			haveFmt = true
		case "data":
			if !haveFmt {
				return wavInfo{}, errBadWAV
			}
			w.data = b[body:end]
			return w, nil
		}
		pos = end + size%2
	}
	return wavInfo{}, errBadWAV
}

func buildWAV(rate uint32, channels, bits uint16, pcm []byte) []byte {
	var buf bytes.Buffer
	le := func(v any) { _ = binary.Write(&buf, binary.LittleEndian, v) }
	blockAlign := channels * bits / 8
	buf.WriteString("RIFF")
	le(uint32(36 + len(pcm)))
	buf.WriteString("WAVEfmt ")
	le(uint32(16))
	le(uint16(1))
	le(channels)
	le(rate)
	le(rate * uint32(blockAlign))
	le(blockAlign)
	le(bits)
	buf.WriteString("data")
	le(uint32(len(pcm)))
	buf.Write(pcm)
	return buf.Bytes()
}

// WAVDuration is the length of a PCM WAV in seconds.
func WAVDuration(b []byte) (float64, error) {
	w, err := parseWAV(b)
	if err != nil {
		return 0, err
	}
	bytesPerSec := float64(w.rate) * float64(w.channels) * float64(w.bits) / 8
	if bytesPerSec == 0 {
		return 0, errBadWAV
	}
	return float64(len(w.data)) / bytesPerSec, nil
}

// joinWAV concatenates the samples of parts under one header. All parts
// must share sample rate, channels and bits. One part is returned as is.
func joinWAV(parts [][]byte) ([]byte, error) {
	if len(parts) == 0 {
		return nil, errors.New("no WAV files to join")
	}
	infos := make([]wavInfo, len(parts))
	for i, p := range parts {
		w, err := parseWAV(p)
		if err != nil {
			return nil, err
		}
		infos[i] = w
		f := infos[0]
		if w.rate != f.rate || w.channels != f.channels || w.bits != f.bits {
			return nil, fmt.Errorf("WAV formats differ: %d Hz/%d ch/%d bit and %d Hz/%d ch/%d bit",
				f.rate, f.channels, f.bits, w.rate, w.channels, w.bits)
		}
	}
	if len(parts) == 1 {
		return parts[0], nil
	}
	var pcm []byte
	for _, w := range infos {
		pcm = append(pcm, w.data...)
	}
	f := infos[0]
	return buildWAV(f.rate, f.channels, f.bits, pcm), nil
}

// HalveWAVRate returns a 16-bit mono PCM WAV at half its sample rate, each
// output sample the average of two input samples. It keeps the duration and
// halves the size (a smaller upload for transcription).
func HalveWAVRate(b []byte) ([]byte, error) {
	w, err := parseWAV(b)
	if err != nil {
		return nil, err
	}
	if w.channels != 1 || w.bits != 16 || w.rate < 2 {
		return nil, fmt.Errorf("halve WAV: need 16-bit mono PCM, got %d-bit, %d channels", w.bits, w.channels)
	}
	n := len(w.data) / 4
	pcm := make([]byte, n*2)
	for i := 0; i < n; i++ {
		a := int32(int16(binary.LittleEndian.Uint16(w.data[4*i:])))
		c := int32(int16(binary.LittleEndian.Uint16(w.data[4*i+2:])))
		binary.LittleEndian.PutUint16(pcm[2*i:], uint16(int16((a+c)/2)))
	}
	return buildWAV(w.rate/2, 1, 16, pcm), nil
}
