package core

import (
	"fmt"
	"strconv"
)

// FormatBytes renders a size the way the original did: "1023 B", "1.00 KB",
// "12.3 MB", "456 GB" (powers of 1024, three significant digits).
func FormatBytes(bytes uint64) string {
	units := [...]string{"B", "KB", "MB", "GB", "TB", "PB"}
	if bytes < 1024 {
		return fmt.Sprintf("%d B", bytes)
	}
	v := float64(bytes)
	u := 0
	for v >= 1024 && u < len(units)-1 {
		v /= 1024
		u++
	}
	prec := 2
	switch {
	case v >= 100:
		prec = 0
	case v >= 10:
		prec = 1
	}
	return strconv.FormatFloat(v, 'f', prec, 64) + " " + units[u]
}

// FormatDuration renders milliseconds: "250 ms", "4.2 s", "3m 07s".
func FormatDuration(ms uint64) string {
	switch {
	case ms < 1000:
		return fmt.Sprintf("%d ms", ms)
	case ms < 60_000:
		return strconv.FormatFloat(float64(ms)/1000, 'f', 1, 64) + " s"
	}
	secs := ms / 1000
	return fmt.Sprintf("%dm %02ds", secs/60, secs%60)
}
