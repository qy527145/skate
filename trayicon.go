package main

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"
)

// trayIconPNG renders a 32x32 monochrome (template) skateboard menu bar icon.
func trayIconPNG() []byte {
	const size = 32
	const ss = 4
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	inside := func(x, y float64) bool {
		// Deck: horizontal rounded bar with slightly raised ends.
		if segDist(x, y, 6.5, 12.5, 25.5, 12.5) <= 2.2 {
			return true
		}
		// Trucks.
		if x >= 8.8 && x <= 11.2 && y >= 12 && y <= 22.5 {
			return true
		}
		if x >= 20.8 && x <= 23.2 && y >= 12 && y <= 22.5 {
			return true
		}
		// Wheels.
		if math.Hypot(x-10, y-21.8) <= 2.7 || math.Hypot(x-22, y-21.8) <= 2.7 {
			return true
		}
		return false
	}
	for py := 0; py < size; py++ {
		for px := 0; px < size; px++ {
			hits := 0
			for sy := 0; sy < ss; sy++ {
				for sx := 0; sx < ss; sx++ {
					x := float64(px) + (float64(sx)+0.5)/ss
					y := float64(py) + (float64(sy)+0.5)/ss
					if inside(x, y) {
						hits++
					}
				}
			}
			if hits == 0 {
				continue
			}
			a := uint8(255 * hits / (ss * ss))
			img.SetNRGBA(px, py, color.NRGBA{R: 0, G: 0, B: 0, A: a})
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

func segDist(px, py, ax, ay, bx, by float64) float64 {
	dx, dy := bx-ax, by-ay
	l2 := dx*dx + dy*dy
	t := 0.0
	if l2 > 0 {
		t = ((px-ax)*dx + (py-ay)*dy) / l2
		if t < 0 {
			t = 0
		} else if t > 1 {
			t = 1
		}
	}
	return math.Hypot(px-(ax+t*dx), py-(ay+t*dy))
}
