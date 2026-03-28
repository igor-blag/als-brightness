package main

// buildIcon generates a 16x16 ICO with a sun icon.
// cctK controls color: warm (~3000K) = orange, neutral (~5500K) = yellow, cool (~8000K) = blue.
// luxNorm (0.0-1.0) controls brightness of the icon.
func buildIcon(cctK int, luxNorm float64) []byte {
	w, h := 16, 16
	pixels := make([]byte, w*h*4)

	ir, ig, ib := cctToIconRGB(cctK)

	// Scale by lux (floor 30% so icon is always visible)
	bright := 0.3 + 0.7*luxNorm
	ir = uint8(float64(ir) * bright)
	ig = uint8(float64(ig) * bright)
	ib = uint8(float64(ib) * bright)

	cx, cy := 7.5, 7.5

	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			dx := float64(x) - cx
			dy := float64(y) - cy
			dist := dx*dx + dy*dy
			off := ((h - 1 - y) * w * 4) + x*4

			if dist <= 25.0 { // r=5
				pixels[off+0] = ib
				pixels[off+1] = ig
				pixels[off+2] = ir
				pixels[off+3] = 0xFF
			} else if dist <= 36.0 { // r=6 anti-alias
				pixels[off+0] = uint8(float64(ib) * 0.7)
				pixels[off+1] = uint8(float64(ig) * 0.7)
				pixels[off+2] = uint8(float64(ir) * 0.7)
				pixels[off+3] = 0x80
			}
		}
	}

	return wrapICO(pixels, w, h)
}

// cctToIconRGB maps CCT to saturated, vivid colors for the tray icon.
// Not physically accurate — optimized for visibility at 16x16.
func cctToIconRGB(cctK int) (r, g, b uint8) {
	t := float64(cctK)
	if t < 3000 {
		t = 3000
	}
	if t > 8000 {
		t = 8000
	}

	lerp := func(a, b, f float64) uint8 {
		v := a + (b-a)*f
		if v < 0 {
			return 0
		}
		if v > 255 {
			return 255
		}
		return uint8(v)
	}

	if t <= 5500 {
		// Warm orange (3000K) → Yellow (5500K)
		f := (t - 3000) / 2500
		return lerp(255, 255, f), lerp(140, 210, f), lerp(20, 60, f)
	}
	// Yellow (5500K) → Cool blue (8000K)
	f := (t - 5500) / 2500
	return lerp(255, 120, f), lerp(210, 170, f), lerp(60, 255, f)
}

func wrapICO(pixels []byte, w, h int) []byte {
	dataOffset := 6 + 16
	bmpSize := 40 + len(pixels)
	ico := []byte{0, 0, 1, 0, 1, 0}
	ico = append(ico,
		byte(w), byte(h), 0, 0, 1, 0, 32, 0,
		byte(bmpSize), byte(bmpSize >> 8), byte(bmpSize >> 16), byte(bmpSize >> 24),
		byte(dataOffset), byte(dataOffset >> 8), byte(dataOffset >> 16), byte(dataOffset >> 24),
	)
	ico = append(ico,
		40, 0, 0, 0,
		byte(w), 0, 0, 0,
		byte(h*2), 0, 0, 0,
		1, 0, 32, 0,
		0, 0, 0, 0, 0, 0, 0, 0,
		0, 0, 0, 0, 0, 0, 0, 0,
		0, 0, 0, 0, 0, 0, 0, 0,
	)
	ico = append(ico, pixels...)
	return ico
}

// Default icon (warm yellow, medium brightness)
var iconData = buildIcon(5500, 0.6)
