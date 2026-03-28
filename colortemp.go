package main

import "math"

// cctToRGBGains converts color temperature in Kelvin to DDC/CI RGB gain values.
// Uses Tanner Helland's blackbody approximation, normalized so the brightest channel
// stays at the monitor's native gain (default 50) and weaker channels are reduced below it.
// This avoids "washed out" colors that happen when gains are pushed above native level.
func cctToRGBGains(cctK int, nativeGain int) (r, g, b int) {
	temp := float64(cctK) / 100.0

	var rf, gf, bf float64

	// Red
	if temp <= 66 {
		rf = 255
	} else {
		rf = 329.698727446 * math.Pow(temp-60, -0.1332047592)
	}

	// Green
	if temp <= 66 {
		gf = 99.4708025861*math.Log(temp) - 161.1195681661
	} else {
		gf = 288.1221695283 * math.Pow(temp-60, -0.0755148492)
	}

	// Blue
	if temp >= 66 {
		bf = 255
	} else if temp <= 19 {
		bf = 0
	} else {
		bf = 138.5177312231*math.Log(temp-10) - 305.0447927307
	}

	// Clamp to 0-255
	rf = math.Max(0, math.Min(255, rf))
	gf = math.Max(0, math.Min(255, gf))
	bf = math.Max(0, math.Min(255, bf))

	// Normalize: max channel = nativeGain, others proportionally lower
	maxVal := math.Max(rf, math.Max(gf, bf))
	if maxVal < 1 {
		return nativeGain, nativeGain, nativeGain
	}

	native := float64(nativeGain)
	return int(math.Round(rf / maxVal * native)),
		int(math.Round(gf / maxVal * native)),
		int(math.Round(bf / maxVal * native))
}

// ambientToTargetCCT maps ambient sensor CCT to target monitor CCT, clamped to [min, max].
func ambientToTargetCCT(ambientCCT float64, minCCT, maxCCT int) int {
	cct := int(math.Round(ambientCCT))
	if cct < minCCT {
		return minCCT
	}
	if cct > maxCCT {
		return maxCCT
	}
	return cct
}
