package imaging

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"os"
	"testing"
)

// The puzzles whose pictures are in testdata: src_<p>.png is what the
// Scrambler returned, want_<p>.png the reference output made by
// testdata/make_want.py.
var goldenPuzzles = []string{"THREE", "PYRA", "MEGA", "CLOCK"}

// How far Prepare's output may be from the reference, per channel, after each
// colour is multiplied by its alpha (the colour a viewer sees). The two
// scalers round differently by up to 3 levels, and the contrast step doubles
// that. Measured on 2026-12-13: at most 7 (MEGA, 50 pixels), mean at most 0.24.
const (
	maxGoldenDiff     = 8
	maxGoldenMeanDiff = 0.5
)

func readPNG(t *testing.T, name string) (raw []byte, img image.Image) {
	t.Helper()
	raw, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	img, err = png.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	return raw, img
}

// Prepare's output matches the reference: same size, and every pixel within
// maxGoldenDiff of it.
func TestPrepareMatchesReference(t *testing.T) {
	for _, p := range goldenPuzzles {
		t.Run(p, func(t *testing.T) {
			src, _ := readPNG(t, "src_"+p+".png")
			_, want := readPNG(t, "want_"+p+".png")

			out, err := Prepare(base64.StdEncoding.EncodeToString(src))
			if err != nil {
				t.Fatal(err)
			}
			got, err := png.Decode(bytes.NewReader(out))
			if err != nil {
				t.Fatalf("output isn't a PNG: %v", err)
			}
			if got.Bounds() != want.Bounds() {
				t.Fatalf("size = %v, want %v", got.Bounds(), want.Bounds())
			}

			worst, at := 0, image.Point{}
			var total, n int
			b := want.Bounds()
			for y := b.Min.Y; y < b.Max.Y; y++ {
				for x := b.Min.X; x < b.Max.X; x++ {
					d := diff(got.At(x, y), want.At(x, y))
					total += d
					n++
					if d > worst {
						worst, at = d, image.Pt(x, y)
					}
				}
			}
			mean := float64(total) / float64(n)
			t.Logf("largest difference %d at %v, mean %.3f", worst, at, mean)
			if worst > maxGoldenDiff {
				t.Errorf("pixel %v differs by %d: got %v, want %v", at, worst, got.At(at.X, at.Y), want.At(at.X, at.Y))
			}
			if mean > maxGoldenMeanDiff {
				t.Errorf("mean difference = %.3f, want at most %.1f", mean, maxGoldenMeanDiff)
			}
		})
	}
}

// diff is the largest difference between two colours in any channel, with
// each colour multiplied by its alpha, in 8-bit levels.
func diff(a, b color.Color) int {
	ar, ag, ab, aa := a.RGBA()
	br, bg, bb, ba := b.RGBA()
	worst := 0
	for _, pair := range [][2]uint32{{ar, br}, {ag, bg}, {ab, bb}, {aa, ba}} {
		d := int(pair[0]>>8) - int(pair[1]>>8)
		worst = max(worst, d, -d)
	}
	return worst
}

func TestPrepareSize(t *testing.T) {
	src, _ := readPNG(t, "src_THREE.png")
	out, err := Prepare(base64.StdEncoding.EncodeToString(src))
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Width != Width || cfg.Height != Height {
		t.Errorf("size = %dx%d, want %dx%d", cfg.Width, cfg.Height, Width, Height)
	}
}

func TestPrepareRejects(t *testing.T) {
	tests := []struct {
		name, b64 string
	}{
		{"not base64", "not base64 at all!"},
		{"not a PNG", base64.StdEncoding.EncodeToString([]byte("GIF89a, not a PNG"))},
		{"empty", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if out, err := Prepare(tt.b64); err == nil {
				t.Errorf("Prepare succeeded with %d bytes, want an error", len(out))
			}
		})
	}
}

// The contrast step on four pixels whose mean grey is known.
func TestRaiseContrast(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 2, 2))
	img.SetNRGBA(0, 0, color.NRGBA{100, 100, 100, 255})
	img.SetNRGBA(1, 0, color.NRGBA{140, 140, 140, 255})
	img.SetNRGBA(0, 1, color.NRGBA{250, 10, 120, 128}) // grey 74.75 + 5.87 + 13.68 = 94.3, so 94
	img.SetNRGBA(1, 1, color.NRGBA{0, 0, 0, 0})        // transparent, counts as grey 0
	// The mean grey is (100 + 140 + 94 + 0) / 4 = 83.5, rounded up to 84.
	raiseContrast(img, 2)

	want := map[image.Point]color.NRGBA{
		{0, 0}: {116, 116, 116, 255}, // 84 + 2·(100 − 84)
		{1, 0}: {196, 196, 196, 255},
		{0, 1}: {255, 0, 156, 128}, // 416 and −64 are clamped; alpha kept
		{1, 1}: {0, 0, 0, 0},
	}
	for p, w := range want {
		if got := img.NRGBAAt(p.X, p.Y); got != w {
			t.Errorf("pixel %v = %v, want %v", p, got, w)
		}
	}
}
