package ui

import (
	"testing"
	"unicode/utf8"
)

func TestMeterPlain(t *testing.T) {
	prev := Enabled
	Enabled = false
	t.Cleanup(func() { Enabled = prev })

	if got := Meter(50, 10); got != "#####-----" {
		t.Fatalf("50%%: %q", got)
	}
	if got := Meter(0, 4); got != "----" {
		t.Fatalf("0%%: %q", got)
	}
	if got := Meter(100, 4); got != "####" {
		t.Fatalf("100%%: %q", got)
	}
	if got := Meter(1, 10); !stringsHasPrefix(got, "#") {
		t.Fatalf("small pct should still fill one cell: %q", got)
	}
}

func TestMeterColor(t *testing.T) {
	prev := Enabled
	Enabled = true
	t.Cleanup(func() { Enabled = prev })

	full := Strip(Meter(100, 4))
	if full != "████" {
		t.Fatalf("full meter: %q", full)
	}
	empty := Strip(Meter(0, 4))
	if empty != "░░░░" {
		t.Fatalf("empty meter: %q", empty)
	}
}

func TestSparklineScalesFromZero(t *testing.T) {
	prev := Enabled
	Enabled = false
	t.Cleanup(func() { Enabled = prev })

	if got := Sparkline([]float64{0, 100}, 8, 0, nil); got != ".@" {
		t.Fatalf("scale: %q", got)
	}
	if got := Sparkline([]float64{100}, 8, 0, nil); got != "@" {
		t.Fatalf("short series should not be padded: %q", got)
	}
	if got := Sparkline(nil, 3, 0, nil); got != "   " {
		t.Fatalf("empty: %q", got)
	}
	wide := Sparkline([]float64{0, 0, 100, 100}, 2, 0, nil)
	if wide != ".@" {
		t.Fatalf("bucket: %q", wide)
	}
	if got := Sparkline([]float64{25}, 8, 100, nil); got != "-" {
		t.Fatalf("percent axis: %q", got)
	}
}

func TestSparklineColorWidth(t *testing.T) {
	prev := Enabled
	Enabled = true
	t.Cleanup(func() { Enabled = prev })

	got := Sparkline([]float64{1, 2, 3, 4}, 8, 0, Cyan)
	if n := utf8.RuneCountInString(Strip(got)); n != 4 {
		t.Fatalf("width %d: %q", n, Strip(got))
	}
	if !stringsContains(Strip(got), "▁") && !stringsContains(Strip(got), "█") {
		t.Fatalf("expected blocks, got %q", Strip(got))
	}
}

func stringsHasPrefix(s, p string) bool { return len(s) >= len(p) && s[:len(p)] == p }

func stringsContains(s, sub string) bool {
	return len(sub) == 0 || (len(s) >= len(sub) && (s == sub || len(s) > 0 && contains(s, sub)))
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
