package ui

import "fmt"

// Colours, as the original app drew them.
var (
	dirColor   = rgb{70, 90, 120}   // folder tiles
	noExtColor = rgb{120, 140, 160} // files without an extension
)

type rgb [3]uint8

func (c rgb) css() string { return fmt.Sprintf("#%02x%02x%02x", c[0], c[1], c[2]) }

// colorForExtension hashes an extension (FNV-1a) into a stable hue, saturation
// and lightness, in float32 like the original.
func colorForExtension(ext string) rgb {
	if ext == "" {
		return noExtColor
	}
	h := uint32(2166136261)
	for i := 0; i < len(ext); i++ {
		h ^= uint32(ext[i])
		h *= 16777619
	}
	hue := float32(h % 360)
	sat := float32(0.55) + float32((h>>9)%30)/100
	light := float32(0.42) + float32((h>>17)%20)/100
	return hslToRGB(hue, sat, light)
}

func hslToRGB(h, s, l float32) rgb {
	c := float32(float32(1)-abs32(float32(2*l)-1)) * s
	x := float32(c * (1 - abs32(mod32(float32(h/60), 2)-1)))
	m := l - float32(c/2)
	var r, g, b float32
	switch hi := uint32(h); {
	case hi < 60:
		r, g, b = c, x, 0
	case hi < 120:
		r, g, b = x, c, 0
	case hi < 180:
		r, g, b = 0, c, x
	case hi < 240:
		r, g, b = 0, x, c
	case hi < 300:
		r, g, b = x, 0, c
	default:
		r, g, b = c, 0, x
	}
	return rgb{toU8(float32(r+m) * 255), toU8(float32(g+m) * 255), toU8(float32(b+m) * 255)}
}

func abs32(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}

// mod32 is Rust's % on f32: the remainder with the dividend's sign.
func mod32(a, b float32) float32 {
	q := float32(int64(a / b))
	return a - float32(q*b)
}

// toU8 is Rust's `as u8` on a float: truncate, saturate at 0 and 255.
func toU8(v float32) uint8 {
	switch {
	case v != v || v <= 0:
		return 0
	case v >= 255:
		return 255
	}
	return uint8(v)
}
