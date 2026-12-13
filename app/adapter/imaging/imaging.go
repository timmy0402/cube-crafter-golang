// Package imaging prepares a scramble's picture for Discord: the Scrambler's
// small PNG is scaled up and its contrast raised, so it reads well in an embed.
package imaging

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/png"

	"golang.org/x/image/draw"
)

// The size of every prepared picture, in pixels. Pictures of every puzzle get
// this size, whatever their own shape.
const (
	Width  = 500
	Height = 300
)

// contrastFactor is how far each colour moves away from the picture's mean
// grey: 2 doubles the distance.
const contrastFactor = 2

// Prepare turns a scramble's picture, a base64 PNG from the Scrambler, into
// the PNG the bot sends: scaled to Width×Height with a bicubic (Catmull-Rom)
// filter, then with its contrast doubled.
func Prepare(b64 string) ([]byte, error) {
	raw, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return nil, fmt.Errorf("imaging: decode base64: %w", err)
	}
	src, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("imaging: decode PNG: %w", err)
	}

	// Scaling works on premultiplied colours (image.RGBA), so a transparent
	// pixel's colour doesn't bleed into its neighbours. It runs as two passes,
	// width then height, with an 8-bit image between them: the first pass's
	// overshoot at sharp edges is clipped before the second, as in Pillow,
	// whose output this matches.
	wide := image.NewRGBA(image.Rect(0, 0, Width, src.Bounds().Dy()))
	draw.CatmullRom.Scale(wide, wide.Bounds(), src, src.Bounds(), draw.Src, nil)
	scaled := image.NewRGBA(image.Rect(0, 0, Width, Height))
	draw.CatmullRom.Scale(scaled, scaled.Bounds(), wide, wide.Bounds(), draw.Src, nil)

	// Contrast works on straight colours, with alpha kept as it is.
	out := image.NewNRGBA(scaled.Bounds())
	draw.Draw(out, out.Bounds(), scaled, image.Point{}, draw.Src)
	raiseContrast(out, contrastFactor)

	var buf bytes.Buffer
	if err := png.Encode(&buf, out); err != nil {
		return nil, fmt.Errorf("imaging: encode PNG: %w", err)
	}
	return buf.Bytes(), nil
}

// raiseContrast moves each colour channel of img away from the picture's mean
// grey by factor: c becomes mean + factor·(c − mean), clamped to 0–255. The
// mean is over every pixel, transparent ones included, and rounded to a whole
// level. Alpha is unchanged.
func raiseContrast(img *image.NRGBA, factor int) {
	b := img.Bounds()
	if b.Empty() {
		return
	}
	var sum uint64
	for y := range b.Dy() {
		row := img.Pix[y*img.Stride : y*img.Stride+b.Dx()*4]
		for i := 0; i < len(row); i += 4 {
			sum += uint64(luma(row[i], row[i+1], row[i+2]))
		}
	}
	mean := int(float64(sum)/float64(b.Dx()*b.Dy()) + 0.5)

	for y := range b.Dy() {
		row := img.Pix[y*img.Stride : y*img.Stride+b.Dx()*4]
		for i := 0; i < len(row); i += 4 {
			for c := i; c < i+3; c++ {
				row[c] = clamp8(mean + factor*(int(row[c])-mean))
			}
		}
	}
}

// luma is a colour's grey level, ITU-R 601-2: (299R + 587G + 114B) / 1000,
// in 16-bit fixed point and rounded.
func luma(r, g, b uint8) uint32 {
	return (19595*uint32(r) + 38470*uint32(g) + 7471*uint32(b) + 0x8000) >> 16
}

func clamp8(v int) uint8 {
	return uint8(min(max(v, 0), 255))
}
