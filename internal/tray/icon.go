package tray

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"math"
)

var (
	heartColor = color.NRGBA{0xe0, 0x45, 0x7b, 0xff}
	boltColor  = color.NRGBA{0xff, 0xd1, 0x66, 0xff}
)

// bolt is the lightning bolt of the panel icon (static/icon.svg), in a 64x64 box.
var bolt = [][2]float64{{35, 15}, {24, 34}, {32, 34}, {28, 50}, {42, 27}, {34, 27}, {38, 15}}

// inHeart reports whether (x, y) in a 64x64 box is inside the heart.
func inHeart(x, y float64) bool {
	// classic heart curve (x²+y²-1)³ - x²y³ <= 0, mapped onto the box
	u := (x - 32) / 22
	v := -(y - 33) / 21
	a := u*u + v*v - 1
	return a*a*a-u*u*v*v*v <= 0
}

// inPolygon is an even-odd point-in-polygon test.
func inPolygon(x, y float64, p [][2]float64) bool {
	in := false
	for i, j := 0, len(p)-1; i < len(p); j, i = i, i+1 {
		xi, yi, xj, yj := p[i][0], p[i][1], p[j][0], p[j][1]
		if (yi > y) != (yj > y) && x < (xj-xi)*(y-yi)/(yj-yi)+xi {
			in = !in
		}
	}
	return in
}

// Render draws the tray icon (heart with a lightning bolt, transparent background) at size x size.
func Render(size int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	const ss = 4 // 4x4 supersampling for smooth edges
	scale := 64 / float64(size)
	for py := 0; py < size; py++ {
		for px := 0; px < size; px++ {
			var r, g, b, n float64
			for sy := 0; sy < ss; sy++ {
				for sx := 0; sx < ss; sx++ {
					x := (float64(px) + (float64(sx)+0.5)/ss) * scale
					y := (float64(py) + (float64(sy)+0.5)/ss) * scale
					var c color.NRGBA
					switch {
					case inPolygon(x, y, bolt):
						c = boltColor
					case inHeart(x, y):
						c = heartColor
					default:
						continue
					}
					r += float64(c.R)
					g += float64(c.G)
					b += float64(c.B)
					n++
				}
			}
			if n == 0 {
				continue
			}
			img.SetNRGBA(px, py, color.NRGBA{
				uint8(math.Round(r / n)), uint8(math.Round(g / n)), uint8(math.Round(b / n)),
				uint8(math.Round(255 * n / (ss * ss))),
			})
		}
	}
	return img
}

// PNG returns the icon as PNG bytes.
func PNG(size int) []byte {
	var buf bytes.Buffer
	png.Encode(&buf, Render(size)) // cannot fail on a bytes.Buffer
	return buf.Bytes()
}

// ICO returns a Windows .ico holding one 32-bit BMP image per size.
func ICO(sizes ...int) []byte {
	var imgs [][]byte
	for _, s := range sizes {
		imgs = append(imgs, icoBMP(Render(s)))
	}
	var buf bytes.Buffer
	le := binary.LittleEndian
	binary.Write(&buf, le, [3]uint16{0, 1, uint16(len(sizes))}) // reserved, type 1 = icon, count
	off := 6 + 16*len(sizes)
	for i, s := range sizes {
		d := uint8(s)
		if s >= 256 {
			d = 0
		}
		buf.Write([]byte{d, d, 0, 0})                                        // width, height, palette, reserved
		binary.Write(&buf, le, [2]uint16{1, 32})                             // planes, bits per pixel
		binary.Write(&buf, le, [2]uint32{uint32(len(imgs[i])), uint32(off)}) // size, offset
		off += len(imgs[i])
	}
	for _, b := range imgs {
		buf.Write(b)
	}
	return buf.Bytes()
}

// icoBMP encodes img as an ICO image entry: BITMAPINFOHEADER, bottom-up BGRA rows, AND mask.
func icoBMP(img *image.NRGBA) []byte {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	maskStride := ((w + 31) / 32) * 4
	var buf bytes.Buffer
	le := binary.LittleEndian
	binary.Write(&buf, le, struct {
		Size          uint32
		Width, Height int32
		Planes, Bits  uint16
		Compression   uint32
		ImageSize     uint32
		XPPM, YPPM    int32
		Used, Import  uint32
	}{40, int32(w), int32(2 * h), 1, 32, 0, uint32(w*h*4 + maskStride*h), 0, 0, 0, 0})
	for y := h - 1; y >= 0; y-- {
		for x := 0; x < w; x++ {
			c := img.NRGBAAt(x, y)
			buf.Write([]byte{c.B, c.G, c.R, c.A})
		}
	}
	// AND mask: all zero, the alpha channel decides transparency
	buf.Write(make([]byte, maskStride*h))
	return buf.Bytes()
}
