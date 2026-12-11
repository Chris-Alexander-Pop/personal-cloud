package vm

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/your-org/personal-cloud/cli/internal/ui"
)

func TestDashboardNumbers(t *testing.T) {
	out := ui.Strip(Dashboard(richView(false), 100, 48))
	for _, want := range []string{
		"cloud",
		"14d 6h",
		"25.0%",
		"iowait 5.0%",
		"50.0%",
		"3.8 GiB",
		"7.6 GiB",
		"61.0%",
		"100.0 GiB",
		"eth0",
		"1.0 MiB/s",
		"2.0 MiB/s",
		"vda",
		"54.0",
		"x86_pkg_temp",
		"snapshot",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q\n%s", want, out)
		}
	}
	for _, ban := range []string{"veth", "loop0", "vda1", "overlay2"} {
		if strings.Contains(out, ban) {
			t.Errorf("should hide %q\n%s", ban, out)
		}
	}
}

func TestDashboardFits(t *testing.T) {
	v := richView(true)
	for _, cols := range []int{40, 80, 120} {
		out := Dashboard(v, cols, 24)
		lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
		if len(lines) > 24 {
			t.Errorf("cols %d: %d lines\n%s", cols, len(lines), out)
		}
		for i, ln := range lines {
			if n := utf8.RuneCountInString(ui.Strip(ln)); n > cols {
				t.Errorf("cols %d line %d width %d: %q", cols, i+1, n, ui.Strip(ln))
			}
		}
	}
}

func TestDashboardListsEachIfaceWhenTall(t *testing.T) {
	v := richView(false)
	v.Ifaces = append(v.Ifaces, IfaceRate{Name: "tailscale0", RxBps: 1000, TxBps: 1000})
	out := ui.Strip(Dashboard(v, 100, 48))
	if !strings.Contains(out, "eth0") || !strings.Contains(out, "tailscale0") {
		t.Fatalf("expected both ifaces\n%s", out)
	}
	if !strings.Contains(out, "2 ifaces") {
		t.Fatalf("expected summary\n%s", out)
	}
}

func richView(live bool) View {
	prev, cur := fixturePair()
	d := Derive(prev, cur)
	var h History
	h.PushSample(prev.MemPct(), prev.RootPct())
	h.PushRates(d, cur.MemPct(), cur.RootPct())
	opt := Options{SSH: "deploy", Interval: 2 * time.Second, Live: live}
	return Build(opt, cur, d, d.OK, h, 2, "")
}
