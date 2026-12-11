package ui

import (
	"math"
	"strings"
)

// Heat colors s on a 0–100 scale: green, yellow from 70, red from 90.
func Heat(pct float64, s string) string {
	switch {
	case pct >= 90:
		return Red(s)
	case pct >= 70:
		return Yellow(s)
	default:
		return Green(s)
	}
}

// Meter draws a pct-wide bar (0–100). Width is the number of cells.
func Meter(pct float64, width int) string {
	if width < 1 {
		width = 1
	}
	if pct < 0 || math.IsNaN(pct) {
		pct = 0
	}
	if pct > 100 {
		pct = 100
	}
	n := int(math.Round(pct / 100 * float64(width)))
	if pct > 0 && n == 0 {
		n = 1
	}
	if n > width {
		n = width
	}
	if !Enabled {
		return strings.Repeat("#", n) + strings.Repeat("-", width-n)
	}
	return Heat(pct, strings.Repeat("█", n)) + Gray(strings.Repeat("░", width-n))
}

var (
	sparkBlocks = []rune("▁▂▃▄▅▆▇█")
	sparkASCII  = []rune(".:-=+*#@")
)

// Sparkline draws values into at most width columns, oldest on the left.
// The series grows until it fills width, then buckets. scale is the top of
// the axis (100 for percents). scale <= 0 sizes the axis to the peak so a
// quiet network still shows its shape. paint colors each filled cell; nil
// means Brand. An empty series is a short placeholder, not a blank field.
func Sparkline(values []float64, width int, scale float64, paint func(string) string) string {
	if width <= 0 {
		return ""
	}
	if paint == nil {
		paint = Brand
	}
	if len(values) == 0 {
		n := width
		if n > 4 {
			n = 4
		}
		if Enabled {
			return Gray(strings.Repeat("┄", n))
		}
		return strings.Repeat(" ", n)
	}
	draw := len(values)
	if draw > width {
		draw = width
	}
	cols, on := bucketAvg(values, draw)
	top := scale
	if top <= 0 {
		for i, v := range cols {
			if on[i] && v > top {
				top = v
			}
		}
	}
	var b strings.Builder
	for i := 0; i < draw; i++ {
		if !on[i] {
			continue
		}
		idx := 0
		if top > 0 {
			idx = int(math.Round(cols[i] / top * float64(len(sparkBlocks)-1)))
			if idx < 0 {
				idx = 0
			}
			if idx >= len(sparkBlocks) {
				idx = len(sparkBlocks) - 1
			}
		}
		if Enabled {
			b.WriteString(paint(string(sparkBlocks[idx])))
		} else {
			b.WriteRune(sparkASCII[idx])
		}
	}
	return b.String()
}

// bucketAvg maps values into width columns. Short series sit on the right.
func bucketAvg(values []float64, width int) ([]float64, []bool) {
	cols := make([]float64, width)
	on := make([]bool, width)
	n := len(values)
	if n == 0 || width == 0 {
		return cols, on
	}
	if n <= width {
		start := width - n
		for i, v := range values {
			cols[start+i] = v
			on[start+i] = true
		}
		return cols, on
	}
	counts := make([]int, width)
	for i, v := range values {
		b := i * width / n
		if b >= width {
			b = width - 1
		}
		cols[b] += v
		counts[b]++
		on[b] = true
	}
	for i := range cols {
		if counts[i] > 0 {
			cols[i] /= float64(counts[i])
		}
	}
	return cols, on
}
