package render

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func writePNG(t *testing.T, p string, w, h int, c color.Color) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, c)
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

// NOTE: the brief says 28x56, but 2 rows of 20px with one 8px gap is 48; the
// width (2*10+8=28) uses the same rule, so 28x48 is the consistent size.
func TestContactSheet(t *testing.T) {
	dir := t.TempDir()
	red := color.RGBA{255, 0, 0, 255}
	var files []string
	for i := 0; i < 3; i++ {
		p := filepath.Join(dir, "f"+string(rune('0'+i))+".png")
		writePNG(t, p, 10, 20, red)
		files = append(files, p)
	}
	out, err := ContactSheet(files, 2)
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != 28 || b.Dy() != 48 {
		t.Fatalf("size = %dx%d, want 28x48", b.Dx(), b.Dy())
	}
	if r, g, b, _ := img.At(10, 0).RGBA(); r>>8 != 0x11 || g>>8 != 0x11 || b>>8 != 0x11 {
		t.Fatalf("gap pixel not #111111: %v %v %v", r>>8, g>>8, b>>8)
	}
	if r, _, _, _ := img.At(0, 0).RGBA(); r>>8 != 255 {
		t.Fatal("first cell not drawn")
	}
	out, err = ContactSheet(files[:2], 5)
	if err != nil {
		t.Fatal(err)
	}
	img, _ = png.Decode(bytes.NewReader(out))
	if b := img.Bounds(); b.Dx() != 28 || b.Dy() != 20 {
		t.Fatalf("2 images size = %dx%d, want 28x20", b.Dx(), b.Dy())
	}
	if _, err := ContactSheet(nil, 2); err == nil {
		t.Fatal("expected error for no images")
	}
}
