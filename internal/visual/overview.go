package visual

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"os"
	"path/filepath"
	"strconv"
)

const (
	overviewPerSheet = 40
	overviewCols     = 8
	overviewCellW    = 180
	overviewGap      = 8
	digitScale       = 4
)

var overviewBG = color.RGBA{0x11, 0x11, 0x11, 0xff}

// writeOverview lays the frames out in numbered sheets of 40 (8 columns,
// cells 180 px wide) and returns their file names: overview.jpg,
// overview_2.jpg, ... Frame i is shot i+1.
func writeOverview(frames []string, outDir string) ([]string, error) {
	var names []string
	for start := 0; start < len(frames); start += overviewPerSheet {
		end := min(start+overviewPerSheet, len(frames))
		sheet, err := overviewSheet(frames[start:end], start+1)
		if err != nil {
			return nil, err
		}
		name := "overview.jpg"
		if start > 0 {
			name = fmt.Sprintf("overview_%d.jpg", start/overviewPerSheet+1)
		}
		f, err := os.Create(filepath.Join(outDir, name))
		if err != nil {
			return nil, err
		}
		err = jpeg.Encode(f, sheet, &jpeg.Options{Quality: 85})
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return nil, err
		}
		names = append(names, name)
	}
	return names, nil
}

func overviewSheet(frames []string, firstN int) (image.Image, error) {
	cells := make([]image.Image, len(frames))
	cellH := 0
	for i, p := range frames {
		f, err := os.Open(p)
		if err != nil {
			return nil, err
		}
		img, err := jpeg.Decode(f)
		f.Close()
		if err != nil {
			return nil, fmt.Errorf("%s: %w", filepath.Base(p), err)
		}
		cells[i] = shrink(img, overviewCellW)
		cellH = max(cellH, cells[i].Bounds().Dy())
	}
	cols := min(len(cells), overviewCols)
	rows := (len(cells) + cols - 1) / cols
	w := cols*overviewCellW + (cols-1)*overviewGap
	h := rows*cellH + (rows-1)*overviewGap
	sheet := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(sheet, sheet.Bounds(), image.NewUniform(overviewBG), image.Point{}, draw.Src)
	for i, c := range cells {
		x := (i % cols) * (overviewCellW + overviewGap)
		y := (i / cols) * (cellH + overviewGap)
		b := c.Bounds()
		draw.Draw(sheet, image.Rect(x, y, x+b.Dx(), y+b.Dy()), c, b.Min, draw.Src)
		drawNumber(sheet, x+4, y+4, firstN+i)
	}
	return sheet, nil
}

// shrink box-scales img down to width w (never up), keeping its ratio.
func shrink(img image.Image, w int) image.Image {
	b := img.Bounds()
	if b.Dx() <= w {
		return img
	}
	h := max(1, b.Dy()*w/b.Dx())
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		y0, y1 := b.Min.Y+y*b.Dy()/h, b.Min.Y+(y+1)*b.Dy()/h
		for x := 0; x < w; x++ {
			x0, x1 := b.Min.X+x*b.Dx()/w, b.Min.X+(x+1)*b.Dx()/w
			var r, g, bl, n uint32
			for sy := y0; sy < max(y1, y0+1); sy++ {
				for sx := x0; sx < max(x1, x0+1); sx++ {
					cr, cg, cb, _ := img.At(sx, sy).RGBA()
					r, g, bl, n = r+cr, g+cg, bl+cb, n+1
				}
			}
			out.SetRGBA(x, y, color.RGBA{uint8(r / n >> 8), uint8(g / n >> 8), uint8(bl / n >> 8), 0xff})
		}
	}
	return out
}

// drawNumber draws n in white on a black box with its top-left at (x, y).
func drawNumber(dst draw.Image, x, y, n int) {
	s := strconv.Itoa(n)
	pad := digitScale
	w := len(s)*(digitW+1)*digitScale - digitScale + 2*pad
	h := digitH*digitScale + 2*pad
	draw.Draw(dst, image.Rect(x, y, x+w, y+h), image.NewUniform(color.Black), image.Point{}, draw.Src)
	white := image.NewUniform(color.White)
	for i, ch := range s {
		glyph := digits[ch-'0']
		ox := x + pad + i*(digitW+1)*digitScale
		for row := 0; row < digitH; row++ {
			for col := 0; col < digitW; col++ {
				if glyph[row][col] == '#' {
					px, py := ox+col*digitScale, y+pad+row*digitScale
					draw.Draw(dst, image.Rect(px, py, px+digitScale, py+digitScale), white, image.Point{}, draw.Src)
				}
			}
		}
	}
}
