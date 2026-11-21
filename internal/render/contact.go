package render

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
)

const contactGap = 8

// ContactSheet lays PNGs out in a grid (8px gap, #111111 background); columns = min(len, cols).
// Cells are as large as the biggest image; smaller images sit at the cell's top-left.
func ContactSheet(pngs []string, cols int) ([]byte, error) {
	if len(pngs) == 0 {
		return nil, errors.New("tidak ada gambar untuk contact sheet")
	}
	if cols < 1 {
		cols = 1
	}
	cols = min(len(pngs), cols)
	rows := (len(pngs) + cols - 1) / cols
	imgs := make([]image.Image, len(pngs))
	cw, ch := 0, 0
	for i, p := range pngs {
		f, err := os.Open(p)
		if err != nil {
			return nil, err
		}
		img, err := png.Decode(f)
		f.Close()
		if err != nil {
			return nil, err
		}
		imgs[i] = img
		cw, ch = max(cw, img.Bounds().Dx()), max(ch, img.Bounds().Dy())
	}
	w := cols*cw + (cols-1)*contactGap
	h := rows*ch + (rows-1)*contactGap
	sheet := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(sheet, sheet.Bounds(), image.NewUniform(color.RGBA{0x11, 0x11, 0x11, 0xff}), image.Point{}, draw.Src)
	for i, img := range imgs {
		x := (i % cols) * (cw + contactGap)
		y := (i / cols) * (ch + contactGap)
		b := img.Bounds()
		draw.Draw(sheet, image.Rect(x, y, x+b.Dx(), y+b.Dy()), img, b.Min, draw.Over)
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, sheet); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
