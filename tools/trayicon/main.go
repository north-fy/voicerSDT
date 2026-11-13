//go:build ignore

// Command trayicon generates the macOS menu bar template icon.
//
// Template icons must be monochrome with transparency: macOS only uses the
// alpha channel and tints the glyph to match the menu bar. Run it from the
// repository root:
//
//	go run tools/trayicon/main.go
//
// It writes build/trayicon.png (44x44, black with alpha) which main.go embeds
// and passes to SystemTray.SetTemplateIcon.
package main

import (
	"image"
	"image/color"
	"image/png"
	"log"
	"math"
	"os"
)

const (
	size     = 44 // 22pt at 2x
	samples  = 8  // subsamples per axis for antialiasing
	barWidth = 5.0
	radius   = 2.5
)

// bar describes a vertical rounded bar in the 44x44 canvas.
type bar struct {
	centerX float64
	height  float64
}

func main() {
	bars := []bar{
		{centerX: 11.5, height: 10},
		{centerX: 18.5, height: 20},
		{centerX: 25.5, height: 26},
		{centerX: 32.5, height: 16},
	}

	img := image.NewRGBA(image.Rect(0, 0, size, size))
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			inside := 0
			for sy := 0; sy < samples; sy++ {
				for sx := 0; sx < samples; sx++ {
					px := float64(x) + (float64(sx)+0.5)/samples
					py := float64(y) + (float64(sy)+0.5)/samples
					if covered(px, py, bars) {
						inside++
					}
				}
			}
			if inside == 0 {
				continue
			}
			alpha := uint8(math.Round(255 * float64(inside) / (samples * samples)))
			img.Set(x, y, color.NRGBA{R: 0, G: 0, B: 0, A: alpha})
		}
	}

	f, err := os.Create("build/trayicon.png")
	if err != nil {
		log.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		log.Fatal(err)
	}
	log.Println("wrote build/trayicon.png")
}

func covered(x, y float64, bars []bar) bool {
	for _, b := range bars {
		hw := barWidth / 2
		hh := b.height / 2
		if roundedRect(x-b.centerX, y-size/2, hw, hh, radius) {
			return true
		}
	}
	return false
}

// roundedRect reports whether a point relative to the rectangle centre lies
// inside a rounded rectangle with half extents hw/hh and corner radius r.
func roundedRect(dx, dy, hw, hh, r float64) bool {
	qx := math.Abs(dx) - hw + r
	qy := math.Abs(dy) - hh + r
	ax := math.Max(qx, 0)
	ay := math.Max(qy, 0)
	return math.Hypot(ax, ay)+math.Min(math.Max(qx, qy), 0)-r <= 0
}
