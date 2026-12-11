package vm

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/your-org/personal-cloud/cli/internal/ui"
)

// MountView is one filesystem row.
type MountView struct {
	Path       string
	Pct        float64
	Used, Size uint64
}

// TempView is one sensor in degrees Celsius.
type TempView struct {
	Name string
	C    float64
}

// View is the dashboard model for one frame.
type View struct {
	SSH      string
	Host     string
	Interval time.Duration
	Live     bool

	Uptime                     time.Duration
	NCPU                       int
	Load1, Load5, Load15       float64
	HaveRates                  bool
	CPUKnown                   bool
	CPU, IOWait                float64
	Cores                      []CoreRate
	MemPct                     float64
	MemUsed, MemTotal          uint64
	SwapPct                    float64
	SwapUsed, SwapTotal        uint64
	Mounts                     []MountView
	Ifaces                     []IfaceRate
	Disks                      []DiskRate
	Temps                      []TempView
	CPUHist, MemHist, RootHist []float64
	RxHist, TxHist             []float64
	ReadHist, WriteHist        []float64
	RxBps, TxBps               float64
	ReadBps, WriteBps          float64
	Samples                    int
	Taken                      time.Time
	Warn                       string
}

// Build assembles a frame. haveRates is Derived.OK (a real interval elapsed).
func Build(opt Options, cur Sample, d Derived, haveRates bool, hist History, samples int, warn string) View {
	used := uint64(0)
	if cur.MemTotal > cur.MemAvail {
		used = (cur.MemTotal - cur.MemAvail) * 1024
	}
	swapUsed := uint64(0)
	if cur.SwapTotal > cur.SwapFree {
		swapUsed = (cur.SwapTotal - cur.SwapFree) * 1024
	}
	var swapPct float64
	if cur.SwapTotal > 0 {
		swapPct = float64(cur.SwapTotal-cur.SwapFree) / float64(cur.SwapTotal) * 100
		if cur.SwapFree > cur.SwapTotal {
			swapPct = 0
			swapUsed = 0
		}
	}
	v := View{
		SSH:       opt.SSH,
		Host:      cur.Host,
		Interval:  opt.Interval,
		Live:      opt.Live,
		Uptime:    cur.Uptime,
		NCPU:      cur.NCPU,
		Load1:     cur.Load1,
		Load5:     cur.Load5,
		Load15:    cur.Load15,
		HaveRates: haveRates,
		CPUKnown:  haveRates && d.CPUOK,
		CPU:       d.CPU,
		IOWait:    d.IOWait,
		Cores:     d.Cores,
		MemPct:    clampPct(cur.MemPct()),
		MemUsed:   used,
		MemTotal:  cur.MemTotal * 1024,
		SwapPct:   clampPct(swapPct),
		SwapUsed:  swapUsed,
		SwapTotal: cur.SwapTotal * 1024,
		Mounts:    presentMounts(cur.Mounts),
		Ifaces:    d.Ifaces,
		Disks:     d.Disks,
		Temps:     presentTemps(cur.Temps),
		CPUHist:   hist.CPU,
		MemHist:   hist.Mem,
		RootHist:  hist.Root,
		RxHist:    hist.Rx,
		TxHist:    hist.Tx,
		ReadHist:  hist.Read,
		WriteHist: hist.Write,
		RxBps:     d.RxBps,
		TxBps:     d.TxBps,
		ReadBps:   d.ReadBps,
		WriteBps:  d.WriteBps,
		Samples:   samples,
		Taken:     cur.Taken,
		Warn:      warn,
	}
	if !haveRates {
		v.Ifaces = ifaceNamesOnly(cur.Ifaces)
		v.Disks = diskNamesOnly(cur.Disks)
	}
	return v
}

func ifaceNamesOnly(list []Iface) []IfaceRate {
	var out []IfaceRate
	for _, i := range selectedIfaces(list) {
		out = append(out, IfaceRate{Name: i.Name})
	}
	return out
}

func diskNamesOnly(list []Disk) []DiskRate {
	var out []DiskRate
	for _, d := range selectedDisks(list) {
		out = append(out, DiskRate{Name: d.Name})
	}
	return out
}

func presentMounts(mounts []Mount) []MountView {
	var out []MountView
	for _, m := range mounts {
		if !keepMount(m.Path, m.Size) {
			continue
		}
		pct := 0.0
		if m.Size > 0 {
			pct = float64(m.Used) / float64(m.Size) * 100
		}
		out = append(out, MountView{Path: m.Path, Used: m.Used, Size: m.Size, Pct: clampPct(pct)})
	}
	sortMounts(out)
	return out
}

func sortMounts(out []MountView) {
	for i := 1; i < len(out); i++ {
		j := i
		for j > 0 && mountLess(out[j], out[j-1]) {
			out[j], out[j-1] = out[j-1], out[j]
			j--
		}
	}
}

func mountLess(a, b MountView) bool {
	ra, rb := mountRank(a.Path), mountRank(b.Path)
	if ra != rb {
		return ra < rb
	}
	return a.Path < b.Path
}

func presentTemps(temps []Temp) []TempView {
	var out []TempView
	for _, t := range temps {
		out = append(out, TempView{Name: t.Name, C: float64(t.MilliC) / 1000})
	}
	for i := 1; i < len(out); i++ {
		j := i
		for j > 0 && (out[j].C > out[j-1].C || (out[j].C == out[j-1].C && out[j].Name < out[j-1].Name)) {
			out[j], out[j-1] = out[j-1], out[j]
			j--
		}
	}
	if len(out) > 4 {
		out = out[:4]
	}
	return out
}

// Dashboard renders one frame sized to the terminal. It never word-wraps:
// lines longer than cols are clipped so a live redraw stays aligned.
func Dashboard(v View, cols, rows int) string {
	if cols < 40 {
		cols = 40
	}
	// Keep the card readable on ultrawide terminals instead of stretching
	// the stat to the far edge.
	if cols > 88 {
		cols = 88
	}
	if rows < 16 {
		rows = 16
	}
	compact := rows < 36
	var lines []string
	add := func(s string) { lines = append(lines, s) }
	blank := func() { lines = append(lines, "") }

	lines = append(lines, header(v)...)
	blank()

	add(section("CPU", cpuExtra(v), cols))
	add(graphRow(v.CPU, v.CPUHist, v.CPUKnown, cols))
	if !compact && v.CPUKnown && len(v.Cores) > 0 {
		lines = append(lines, coreLines(v.Cores, cols)...)
	}
	blank()

	add(section("Memory", memExtra(v), cols))
	add(graphRow(v.MemPct, v.MemHist, true, cols))
	if v.SwapTotal > 0 {
		add(swapLine(v))
	}
	blank()

	add(section("Disk", "", cols))
	mounts := v.Mounts
	maxM := 6
	if compact {
		maxM = 3
	}
	if len(mounts) > maxM {
		mounts = mounts[:maxM]
	}
	if len(mounts) == 0 {
		add(note("no filesystems reported"))
	}
	for _, m := range mounts {
		add(mountLine(m, v.RootHist, cols))
	}
	blank()

	add(section(netTitle(v), netExtra(v), cols))
	if v.HaveRates {
		add(dualSpark(cols, downGlyph(), upGlyph(), v.RxHist, v.TxHist, ui.Cyan, ui.Orange))
	} else {
		add(note("measuring…"))
	}
	if !compact && len(v.Ifaces) > 1 {
		n := len(v.Ifaces)
		if n > 4 {
			n = 4
		}
		for _, i := range v.Ifaces[:n] {
			add(ifaceLine(i))
		}
	}
	blank()

	add(section(ioTitle(v), ioExtra(v), cols))
	if v.HaveRates {
		add(dualSpark(cols, readLabel(), writeLabel(), v.ReadHist, v.WriteHist, ui.Green, ui.Yellow))
	} else {
		add(note("measuring…"))
	}
	if !compact && len(v.Disks) > 1 {
		n := len(v.Disks)
		if n > 4 {
			n = 4
		}
		for _, d := range v.Disks[:n] {
			add(diskLine(d))
		}
	}

	if len(v.Temps) > 0 {
		blank()
		shown := v.Temps
		if compact && len(shown) > 2 {
			shown = shown[:2]
		}
		add(section("Temp", tempExtra(shown), cols))
	}
	blank()
	add(footer(v, cols))

	for i, ln := range lines {
		lines[i] = fitVisible(ln, cols)
	}
	return strings.Join(lines, "\n") + "\n"
}

func header(v View) []string {
	tag := "vm health"
	if v.SSH != "" {
		tag += " · " + v.SSH
	}
	if v.Live {
		tag += " · every " + v.Interval.String()
	} else {
		tag += " · snapshot"
	}
	name := v.Host
	if name == "" {
		name = "vm"
	}
	load := heatLoad(v, fmt.Sprintf("%.2f %.2f %.2f", v.Load1, v.Load5, v.Load15))
	meta := fmt.Sprintf("%s · up %s · %d vCPU · load %s", ui.Bold(name), formatUptime(v.Uptime), v.NCPU, load)
	bar := brandBar()
	return []string{
		"  " + bar + " " + ui.BoldBrand("pc") + " " + ui.Dim("personal-cloud"),
		"  " + bar + " " + ui.Dim(tag),
		"  " + bar + " " + meta,
	}
}

func cpuExtra(v View) string {
	if !v.CPUKnown {
		return ui.Dim("measuring")
	}
	extra := ui.Heat(v.CPU, fmt.Sprintf("%.1f%%", v.CPU))
	if p := peak(v.CPUHist); p > 0 {
		extra += "  " + ui.Dim("peak "+fmt.Sprintf("%.0f%%", p))
	}
	extra += "  " + ui.Dim("iowait "+fmt.Sprintf("%.1f%%", v.IOWait))
	return extra
}

func memExtra(v View) string {
	return ui.Heat(v.MemPct, fmt.Sprintf("%.1f%%", v.MemPct)) + "  " + ui.Dim(humanBytes(float64(v.MemUsed))+" / "+humanBytes(float64(v.MemTotal)))
}

func netTitle(v View) string {
	switch len(v.Ifaces) {
	case 0:
		return "Network"
	case 1:
		return "Network  " + v.Ifaces[0].Name
	default:
		return fmt.Sprintf("Network  %d ifaces", len(v.Ifaces))
	}
}

func netExtra(v View) string {
	if !v.HaveRates {
		return ui.Dim("measuring")
	}
	return downGlyph() + " " + humanRate(v.RxBps) + "   " + upGlyph() + " " + humanRate(v.TxBps)
}

func ioTitle(v View) string {
	switch len(v.Disks) {
	case 0:
		return "Disk I/O"
	case 1:
		return "Disk I/O  " + v.Disks[0].Name
	default:
		return fmt.Sprintf("Disk I/O  %d disks", len(v.Disks))
	}
}

func ioExtra(v View) string {
	if !v.HaveRates {
		return ui.Dim("measuring")
	}
	return "read " + humanRate(v.ReadBps) + "   write " + humanRate(v.WriteBps)
}

func tempExtra(temps []TempView) string {
	parts := make([]string, 0, len(temps))
	for _, t := range temps {
		label := fmt.Sprintf("%.1f%s", t.C, degree())
		parts = append(parts, heatTemp(t.C, label)+" "+ui.Dim(t.Name))
	}
	return strings.Join(parts, "   ")
}

func swapLine(v View) string {
	return "  " + gutter() + " swap " + ui.Heat(v.SwapPct, fmt.Sprintf("%.1f%%", v.SwapPct)) +
		"   " + ui.Dim(humanBytes(float64(v.SwapUsed))+" / "+humanBytes(float64(v.SwapTotal)))
}

func graphRow(pct float64, hist []float64, known bool, cols int) string {
	meterW, sparkW := graphWidths(cols)
	var meter string
	if !known {
		if ui.Enabled {
			meter = ui.Dim(strings.Repeat("░", meterW))
		} else {
			meter = strings.Repeat("-", meterW)
		}
	} else {
		meter = ui.Meter(pct, meterW)
	}
	spark := ui.Sparkline(hist, sparkW, 100, func(s string) string { return ui.Heat(pct, s) })
	return "  " + gutter() + " " + meter + "  " + spark
}

func graphWidths(cols int) (meter, spark int) {
	meter = 18
	if cols < 70 {
		meter = 12
	}
	if cols < 50 {
		meter = 8
	}
	spark = cols - 6 - meter
	if spark > 42 {
		spark = 42
	}
	if spark < 4 {
		spark = 4
	}
	return meter, spark
}

func mountLine(m MountView, rootHist []float64, cols int) string {
	labelW, meterW := 14, 12
	if cols < 64 {
		labelW, meterW = 8, 8
	}
	label := m.Path
	if utf8.RuneCountInString(label) > labelW {
		label = ellipsize(label, labelW)
	}
	for utf8.RuneCountInString(label) < labelW {
		label += " "
	}
	line := "  " + gutter() + " " + label + " " + ui.Meter(m.Pct, meterW) + "  " +
		ui.Heat(m.Pct, fmt.Sprintf("%5.1f%%", m.Pct)) + "  " +
		ui.Dim(humanBytes(float64(m.Used))+" / "+humanBytes(float64(m.Size)))
	if m.Path == "/" && len(rootHist) > 1 {
		room := cols - vis(line) - 2
		if room > 24 {
			room = 24
		}
		if room >= 8 {
			line += "  " + ui.Sparkline(rootHist, room, 100, func(s string) string { return ui.Heat(m.Pct, s) })
		}
	}
	return line
}

func dualSpark(cols int, leftLabel, rightLabel string, leftH, rightH []float64, leftPaint, rightPaint func(string) string) string {
	// "  │ " + label + " " + spark + "  " + label + " " + spark
	chrome := 4 + vis(leftLabel) + 1 + 2 + vis(rightLabel) + 1
	w := (cols - chrome) / 2
	if w > 30 {
		w = 30
	}
	if w < 4 {
		w = 4
	}
	return "  " + gutter() + " " + leftLabel + " " + ui.Sparkline(leftH, w, 0, leftPaint) +
		"  " + rightLabel + " " + ui.Sparkline(rightH, w, 0, rightPaint)
}

func coreLines(cores []CoreRate, cols int) []string {
	if len(cores) > 16 {
		cores = cores[:16]
	}
	cell := 18
	per := cols / cell
	if per < 1 {
		per = 1
	}
	if per > 6 {
		per = 6
	}
	var lines []string
	for i := 0; i < len(cores); i += per {
		end := i + per
		if end > len(cores) {
			end = len(cores)
		}
		parts := make([]string, 0, end-i)
		for _, c := range cores[i:end] {
			id := c.ID
			if utf8.RuneCountInString(id) < 2 {
				id = " " + id
			}
			parts = append(parts, id+" "+ui.Meter(c.Pct, 6)+" "+ui.Heat(c.Pct, fmt.Sprintf("%3.0f%%", c.Pct)))
		}
		lines = append(lines, "  "+gutter()+" "+strings.Join(parts, "  "))
	}
	return lines
}

func ifaceLine(i IfaceRate) string {
	return "  " + gutter() + " " + fmt.Sprintf("%-12s", i.Name) + "  " +
		downGlyph() + " " + humanRate(i.RxBps) + "   " + upGlyph() + " " + humanRate(i.TxBps)
}

func diskLine(d DiskRate) string {
	return "  " + gutter() + " " + fmt.Sprintf("%-8s", d.Name) + "  read " + humanRate(d.ReadBps) + "   write " + humanRate(d.WriteBps)
}

func footer(v View, cols int) string {
	if v.Warn != "" {
		return "  " + ui.Red(ellipsize(oneLine(v.Warn), cols-2))
	}
	n := len(v.MemHist)
	win := time.Duration(n) * v.Interval
	msg := "sampled"
	if !v.Taken.IsZero() {
		msg += " " + v.Taken.Local().Format("15:04:05")
	}
	if n > 0 && v.Interval > 0 {
		msg += "  ·  window " + formatWindow(win)
	}
	if v.Live {
		msg += "  ·  ctrl-c to stop"
	}
	return "  " + ui.Dim(ellipsize(msg, cols-2))
}

func section(title, extra string, cols int) string {
	left := "  " + brandBar() + " " + ui.Bold(title)
	if strings.TrimSpace(ui.Strip(extra)) == "" {
		return left
	}
	return fitPair(left, extra, cols)
}

func fitPair(left, right string, cols int) string {
	gap := cols - vis(left) - vis(right)
	if gap < 2 {
		return left + "  " + right
	}
	return left + strings.Repeat(" ", gap) + right
}

func note(s string) string {
	return "  " + gutter() + " " + ui.Dim(s)
}

func brandBar() string {
	if ui.Enabled {
		return ui.Brand("▌")
	}
	return "|"
}

func gutter() string {
	if ui.Enabled {
		return ui.Dim("│")
	}
	return "|"
}

func readLabel() string {
	if ui.Enabled {
		return ui.Green("R")
	}
	return "rd"
}

func writeLabel() string {
	if ui.Enabled {
		return ui.Yellow("W")
	}
	return "wr"
}

func downGlyph() string {
	if ui.Enabled {
		return ui.Cyan("↓")
	}
	return "rx"
}

func upGlyph() string {
	if ui.Enabled {
		return ui.Orange("↑")
	}
	return "tx"
}

func degree() string {
	if ui.Enabled {
		return "°C"
	}
	return "C"
}

func heatLoad(v View, s string) string {
	n := float64(v.NCPU)
	if n < 1 {
		n = 1
	}
	switch r := v.Load1 / n; {
	case r >= 1.5:
		return ui.Red(s)
	case r >= 0.8:
		return ui.Yellow(s)
	default:
		return ui.Green(s)
	}
}

func heatTemp(c float64, s string) string {
	switch {
	case c >= 85:
		return ui.Red(s)
	case c >= 70:
		return ui.Yellow(s)
	default:
		return ui.Green(s)
	}
}

func peak(vs []float64) float64 {
	m := 0.0
	for _, v := range vs {
		if v > m {
			m = v
		}
	}
	return m
}

func vis(s string) int { return utf8.RuneCountInString(ui.Strip(s)) }

func fitVisible(s string, cols int) string {
	if cols <= 0 || vis(s) <= cols {
		return s
	}
	plain := ui.Strip(s)
	r := []rune(plain)
	cut := []rune(ellipsis())
	keep := cols - len(cut)
	if keep < 1 {
		if cols > len(r) {
			return plain
		}
		return string(r[:cols])
	}
	if keep > len(r) {
		keep = len(r)
	}
	return string(r[:keep]) + string(cut)
}

func ellipsize(s string, n int) string {
	if n <= 0 || utf8.RuneCountInString(s) <= n {
		return s
	}
	cut := ellipsis()
	keep := n - utf8.RuneCountInString(cut)
	if keep < 1 {
		r := []rune(s)
		if len(r) > n {
			return string(r[:n])
		}
		return s
	}
	r := []rune(s)
	if keep > len(r) {
		keep = len(r)
	}
	return string(r[:keep]) + cut
}

func ellipsis() string {
	if ui.Enabled {
		return "…"
	}
	return "..."
}

func oneLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexAny(s, "\n\r"); i >= 0 {
		s = s[:i]
	}
	return s
}

func humanBytes(n float64) string {
	if n < 0 || mathIsNaN(n) {
		n = 0
	}
	units := []string{"B", "KiB", "MiB", "GiB", "TiB"}
	i := 0
	for n >= 1024 && i < len(units)-1 {
		n /= 1024
		i++
	}
	if i == 0 {
		return fmt.Sprintf("%.0f %s", n, units[i])
	}
	return fmt.Sprintf("%.1f %s", n, units[i])
}

func humanRate(bps float64) string { return humanBytes(bps) + "/s" }

func formatUptime(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	secs := int(d.Seconds())
	days := secs / 86400
	hours := (secs % 86400) / 3600
	mins := (secs % 3600) / 60
	switch {
	case days > 0:
		return fmt.Sprintf("%dd %dh", days, hours)
	case hours > 0:
		return fmt.Sprintf("%dh %dm", hours, mins)
	default:
		return fmt.Sprintf("%dm", mins)
	}
}

func formatWindow(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	s := int(d.Round(time.Second).Seconds())
	if s < 60 {
		return fmt.Sprintf("%ds", s)
	}
	if s < 3600 {
		return fmt.Sprintf("%dm", s/60)
	}
	return fmt.Sprintf("%dh%dm", s/3600, (s%3600)/60)
}

func mathIsNaN(v float64) bool { return v != v }
