// Package vm is the `pc vm` remote-control surface. It SSHes to the
// personal-cloud VM, reads a pipe-delimited /proc snapshot, and turns that
// into a health view. Parsing is separate from SSH so the dashboard can be
// tested without a VM.
package vm

import (
	"bufio"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Sample is one absolute reading. Rates come from two samples.
type Sample struct {
	Host      string
	Uptime    time.Duration
	NCPU      int
	Load1     float64
	Load5     float64
	Load15    float64
	CPU       CPUCounters
	Cores     []CoreCounters
	MemTotal  uint64 // KiB
	MemAvail  uint64 // KiB
	SwapTotal uint64
	SwapFree  uint64
	Mounts    []Mount
	Ifaces    []Iface
	Disks     []Disk
	Temps     []Temp
	Taken     time.Time
}

// CPUCounters are cumulative jiffies from the aggregate `cpu` line.
type CPUCounters struct {
	User, Nice, System, Idle, IOWait, IRQ, SoftIRQ, Steal uint64
}

// Total is the sum of the counters we track.
func (c CPUCounters) Total() uint64 {
	return c.User + c.Nice + c.System + c.Idle + c.IOWait + c.IRQ + c.SoftIRQ + c.Steal
}

// CoreCounters is one logical CPU. Idle and IOWait are separate jiffies.
type CoreCounters struct {
	ID                  string
	Total, Idle, IOWait uint64
}

// Mount is one filesystem from df. Sizes are bytes.
type Mount struct {
	Path       string
	Size, Used uint64
	Avail      uint64
	Pct        float64
}

// Iface is cumulative bytes on one interface.
type Iface struct {
	Name   string
	Rx, Tx uint64
}

// Disk is cumulative 512-byte sectors on one whole disk.
type Disk struct {
	Name                      string
	ReadSectors, WriteSectors uint64
}

// Temp is a thermal zone. MilliC is milli-degrees Celsius.
type Temp struct {
	Name   string
	MilliC int64
}

// MemPct is memory in use, treating MemAvailable as free.
func (s Sample) MemPct() float64 {
	if s.MemTotal == 0 || s.MemAvail >= s.MemTotal {
		return 0
	}
	return float64(s.MemTotal-s.MemAvail) / float64(s.MemTotal) * 100
}

// RootPct is the `/` filesystem used percent, or 0 if it is absent.
func (s Sample) RootPct() float64 {
	for _, m := range s.Mounts {
		if m.Path != "/" || m.Size == 0 {
			continue
		}
		return float64(m.Used) / float64(m.Size) * 100
	}
	return 0
}

// Parse reads one collector snapshot. Unknown keys are ignored so a newer
// VM script can add fields without breaking an older `pc`.
func Parse(raw string) (Sample, error) {
	var s Sample
	sawCPU, sawMem := false, false
	sc := bufio.NewScanner(strings.NewReader(raw))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Split(line, "|")
		if len(f) < 2 {
			return Sample{}, fmt.Errorf("bad snapshot line %q", line)
		}
		switch f[0] {
		case "host":
			s.Host = f[1]
		case "uptime":
			sec, err := u64(f[1])
			if err != nil {
				return Sample{}, fmt.Errorf("uptime: %w", err)
			}
			s.Uptime = time.Duration(sec) * time.Second
		case "ncpu":
			n, err := u64(f[1])
			if err != nil {
				return Sample{}, fmt.Errorf("ncpu: %w", err)
			}
			s.NCPU = int(n)
		case "load":
			if len(f) < 4 {
				return Sample{}, fmt.Errorf("load: short line")
			}
			var err error
			if s.Load1, err = f64(f[1]); err != nil {
				return Sample{}, fmt.Errorf("load: %w", err)
			}
			if s.Load5, err = f64(f[2]); err != nil {
				return Sample{}, fmt.Errorf("load: %w", err)
			}
			if s.Load15, err = f64(f[3]); err != nil {
				return Sample{}, fmt.Errorf("load: %w", err)
			}
		case "cpu":
			c, err := parseCPU(f)
			if err != nil {
				return Sample{}, fmt.Errorf("cpu: %w", err)
			}
			s.CPU = c
			sawCPU = true
		case "core":
			c, err := parseCore(f)
			if err != nil {
				continue
			}
			s.Cores = append(s.Cores, c)
		case "mem":
			if len(f) < 5 {
				return Sample{}, fmt.Errorf("mem: short line")
			}
			var err error
			if s.MemTotal, err = u64(f[1]); err != nil {
				return Sample{}, err
			}
			if s.MemAvail, err = u64(f[2]); err != nil {
				return Sample{}, err
			}
			if s.SwapTotal, err = u64(f[3]); err != nil {
				return Sample{}, err
			}
			if s.SwapFree, err = u64(f[4]); err != nil {
				return Sample{}, err
			}
			sawMem = true
		case "df":
			m, err := parseMount(f)
			if err != nil {
				continue
			}
			s.Mounts = append(s.Mounts, m)
		case "net":
			if len(f) < 4 {
				continue
			}
			rx, err1 := u64(f[2])
			tx, err2 := u64(f[3])
			if err1 != nil || err2 != nil || f[1] == "" {
				continue
			}
			s.Ifaces = append(s.Ifaces, Iface{Name: f[1], Rx: rx, Tx: tx})
		case "disk":
			if len(f) < 4 {
				continue
			}
			rd, err1 := u64(f[2])
			wr, err2 := u64(f[3])
			if err1 != nil || err2 != nil || f[1] == "" {
				continue
			}
			s.Disks = append(s.Disks, Disk{Name: f[1], ReadSectors: rd, WriteSectors: wr})
		case "temp":
			if len(f) < 3 || f[1] == "" {
				continue
			}
			milli, err := strconv.ParseInt(strings.TrimSpace(f[2]), 10, 64)
			if err != nil || milli < 0 {
				continue
			}
			s.Temps = append(s.Temps, Temp{Name: f[1], MilliC: milli})
		}
	}
	if err := sc.Err(); err != nil {
		return Sample{}, err
	}
	if !sawCPU || !sawMem || s.MemTotal == 0 {
		return Sample{}, fmt.Errorf("snapshot missing cpu or memory")
	}
	if s.NCPU == 0 {
		s.NCPU = len(s.Cores)
	}
	if s.NCPU == 0 {
		s.NCPU = 1
	}
	return s, nil
}

func parseCPU(f []string) (CPUCounters, error) {
	nums, err := parseU64s(f[1:], 4, 8)
	if err != nil {
		return CPUCounters{}, err
	}
	return CPUCounters{
		User: nums[0], Nice: nums[1], System: nums[2], Idle: nums[3],
		IOWait: nums[4], IRQ: nums[5], SoftIRQ: nums[6], Steal: nums[7],
	}, nil
}

func parseCore(f []string) (CoreCounters, error) {
	// core|id|total|idle|iowait
	if len(f) < 4 || f[1] == "" {
		return CoreCounters{}, fmt.Errorf("short")
	}
	total, err := u64(f[2])
	if err != nil {
		return CoreCounters{}, err
	}
	idle, err := u64(f[3])
	if err != nil {
		return CoreCounters{}, err
	}
	var iow uint64
	if len(f) > 4 {
		iow, err = u64(f[4])
		if err != nil {
			return CoreCounters{}, err
		}
	}
	return CoreCounters{ID: f[1], Total: total, Idle: idle, IOWait: iow}, nil
}

func parseMount(f []string) (Mount, error) {
	// df|mount|size|used|avail|pct
	if len(f) < 5 || f[1] == "" {
		return Mount{}, fmt.Errorf("short")
	}
	size, err := u64(f[2])
	if err != nil {
		return Mount{}, err
	}
	used, err := u64(f[3])
	if err != nil {
		return Mount{}, err
	}
	avail, err := u64(f[4])
	if err != nil {
		return Mount{}, err
	}
	var pct float64
	if len(f) > 5 && strings.TrimSpace(f[5]) != "" {
		pct, err = f64(f[5])
		if err != nil {
			return Mount{}, err
		}
	}
	return Mount{Path: f[1], Size: size, Used: used, Avail: avail, Pct: pct}, nil
}

func parseU64s(f []string, min, max int) ([]uint64, error) {
	if len(f) < min {
		return nil, fmt.Errorf("want at least %d numbers", min)
	}
	if len(f) > max {
		f = f[:max]
	}
	out := make([]uint64, max)
	for i, s := range f {
		n, err := u64(s)
		if err != nil {
			return nil, err
		}
		out[i] = n
	}
	return out, nil
}

func u64(s string) (uint64, error) {
	return strconv.ParseUint(strings.TrimSpace(s), 10, 64)
}

func f64(s string) (float64, error) {
	return strconv.ParseFloat(strings.TrimSpace(s), 64)
}

func keepMount(path string, size uint64) bool {
	switch path {
	case "/", "/home", "/var", "/opt", "/boot", "/data":
		return true
	}
	if size < 512<<20 {
		return false
	}
	for _, p := range []string{
		"/var/lib/docker", "/var/lib/containerd", "/snap",
		"/run", "/dev", "/proc", "/sys", "/boot/efi", "/tmp",
	} {
		if path == p || strings.HasPrefix(path, p+"/") {
			return false
		}
	}
	if strings.Contains(path, "overlay") || strings.Contains(path, "containerd") {
		return false
	}
	return true
}

func mountRank(path string) int {
	switch path {
	case "/":
		return 0
	case "/home":
		return 1
	case "/var":
		return 2
	case "/opt":
		return 3
	case "/data":
		return 4
	case "/boot":
		return 5
	default:
		return 6
	}
}

func keepIface(name string) bool {
	if name == "" || name == "lo" {
		return false
	}
	for _, p := range []string{"veth", "br-", "docker", "virbr", "cali", "flannel", "cni", "lxc", "dummy"} {
		if strings.HasPrefix(name, p) {
			return false
		}
	}
	return true
}

func selectedIfaces(list []Iface) []Iface {
	var keep []Iface
	for _, i := range list {
		if keepIface(i.Name) {
			keep = append(keep, i)
		}
	}
	if len(keep) > 0 {
		return keep
	}
	for _, i := range list {
		if i.Name != "" && i.Name != "lo" {
			keep = append(keep, i)
		}
	}
	return keep
}

var (
	partNVME = regexp.MustCompile(`^nvme\d+n\d+p\d+$`)
	partMMC  = regexp.MustCompile(`^(mmcblk|nbd)\d+p\d+$`)
	partSCSI = regexp.MustCompile(`^(sd|vd|xvd|hd)[a-z]+\d+$`)
	skipDisk = regexp.MustCompile(`^(loop|ram|fd|sr|dm-|md|zram|zd)`)
)

func keepDisk(name string) bool {
	if name == "" || skipDisk.MatchString(name) {
		return false
	}
	if partNVME.MatchString(name) || partMMC.MatchString(name) || partSCSI.MatchString(name) {
		return false
	}
	return true
}

func selectedDisks(list []Disk) []Disk {
	var keep []Disk
	for _, d := range list {
		if keepDisk(d.Name) {
			keep = append(keep, d)
		}
	}
	if len(keep) > 0 {
		return keep
	}
	for _, d := range list {
		if d.Name != "" && !strings.HasPrefix(d.Name, "loop") && !strings.HasPrefix(d.Name, "ram") {
			keep = append(keep, d)
		}
	}
	return keep
}

// Derived is the delta between two samples.
type Derived struct {
	OK                bool
	CPUOK             bool
	CPU, IOWait       float64
	Cores             []CoreRate
	Ifaces            []IfaceRate
	Disks             []DiskRate
	RxBps, TxBps      float64
	ReadBps, WriteBps float64
}

// CoreRate is one core's busy percent over the interval.
type CoreRate struct {
	ID  string
	Pct float64
}

// IfaceRate is bytes per second on one interface.
type IfaceRate struct {
	Name         string
	RxBps, TxBps float64
}

// DiskRate is bytes per second on one whole disk.
type DiskRate struct {
	Name              string
	ReadBps, WriteBps float64
}

// Derive computes rates. OK is false when the timestamps are not in order.
// CPUOK is false when the jiffy counters did not advance.
func Derive(prev, cur Sample) Derived {
	var d Derived
	dt := cur.Taken.Sub(prev.Taken).Seconds()
	if dt <= 0 {
		return d
	}
	d.OK = true
	d.CPU, d.IOWait, d.CPUOK = cpuRates(prev.CPU, cur.CPU)
	d.Cores = coreRates(prev.Cores, cur.Cores)
	d.Ifaces, d.RxBps, d.TxBps = ifaceRates(prev.Ifaces, cur.Ifaces, dt)
	d.Disks, d.ReadBps, d.WriteBps = diskRates(prev.Disks, cur.Disks, dt)
	return d
}

func cpuRates(prev, cur CPUCounters) (busy, iowait float64, ok bool) {
	if cur.Total() < prev.Total() {
		return 0, 0, false
	}
	total := cur.Total() - prev.Total()
	if total == 0 {
		return 0, 0, false
	}
	idle := deltaU(cur.Idle, prev.Idle)
	iow := deltaU(cur.IOWait, prev.IOWait)
	if idle > total {
		idle = total
	}
	if idle+iow > total {
		iow = total - idle
	}
	busy = float64(total-idle-iow) / float64(total) * 100
	iowait = float64(iow) / float64(total) * 100
	return clampPct(busy), clampPct(iowait), true
}

func coreRates(prev, cur []CoreCounters) []CoreRate {
	pm := make(map[string]CoreCounters, len(prev))
	for _, c := range prev {
		pm[c.ID] = c
	}
	var out []CoreRate
	for _, c := range cur {
		p, ok := pm[c.ID]
		if !ok || c.Total < p.Total {
			continue
		}
		total := c.Total - p.Total
		if total == 0 {
			continue
		}
		idle := deltaU(c.Idle, p.Idle)
		iow := deltaU(c.IOWait, p.IOWait)
		if idle > total {
			idle = total
		}
		if idle+iow > total {
			iow = total - idle
		}
		out = append(out, CoreRate{ID: c.ID, Pct: clampPct(float64(total-idle-iow) / float64(total) * 100)})
	}
	sort.Slice(out, func(i, j int) bool {
		ni, erri := strconv.Atoi(out[i].ID)
		nj, errj := strconv.Atoi(out[j].ID)
		if erri == nil && errj == nil {
			return ni < nj
		}
		return out[i].ID < out[j].ID
	})
	return out
}

func ifaceRates(prev, cur []Iface, dt float64) ([]IfaceRate, float64, float64) {
	pm := make(map[string]Iface, len(prev))
	for _, i := range prev {
		pm[i.Name] = i
	}
	var rates []IfaceRate
	var rx, tx float64
	for _, i := range selectedIfaces(cur) {
		p, ok := pm[i.Name]
		if !ok {
			continue
		}
		r := IfaceRate{Name: i.Name}
		if i.Rx >= p.Rx {
			r.RxBps = float64(i.Rx-p.Rx) / dt
		}
		if i.Tx >= p.Tx {
			r.TxBps = float64(i.Tx-p.Tx) / dt
		}
		rates = append(rates, r)
		rx += r.RxBps
		tx += r.TxBps
	}
	sort.Slice(rates, func(i, j int) bool { return rates[i].Name < rates[j].Name })
	return rates, rx, tx
}

func diskRates(prev, cur []Disk, dt float64) ([]DiskRate, float64, float64) {
	pm := make(map[string]Disk, len(prev))
	for _, d := range prev {
		pm[d.Name] = d
	}
	const sector = 512.0
	var rates []DiskRate
	var rd, wr float64
	for _, d := range selectedDisks(cur) {
		p, ok := pm[d.Name]
		if !ok {
			continue
		}
		r := DiskRate{Name: d.Name}
		if d.ReadSectors >= p.ReadSectors {
			r.ReadBps = float64(d.ReadSectors-p.ReadSectors) * sector / dt
		}
		if d.WriteSectors >= p.WriteSectors {
			r.WriteBps = float64(d.WriteSectors-p.WriteSectors) * sector / dt
		}
		rates = append(rates, r)
		rd += r.ReadBps
		wr += r.WriteBps
	}
	sort.Slice(rates, func(i, j int) bool { return rates[i].Name < rates[j].Name })
	return rates, rd, wr
}

func deltaU(cur, prev uint64) uint64 {
	if cur < prev {
		return 0
	}
	return cur - prev
}

func clampPct(v float64) float64 {
	if v < 0 || math.IsNaN(v) {
		return 0
	}
	if v > 100 {
		return 100
	}
	return v
}

const histMax = 1800

// History is the session sparkline buffer (about an hour at the default interval).
type History struct {
	CPU, Mem, Root      []float64
	Rx, Tx, Read, Write []float64
}

// PushSample records gauges that exist on the first reading.
func (h *History) PushSample(mem, root float64) {
	h.add(&h.Mem, clampPct(mem))
	h.add(&h.Root, clampPct(root))
}

// PushRates records one interval. CPU is omitted when the jiffies did not move.
func (h *History) PushRates(d Derived, mem, root float64) {
	if d.CPUOK {
		h.add(&h.CPU, clampPct(d.CPU))
	}
	h.add(&h.Mem, clampPct(mem))
	h.add(&h.Root, clampPct(root))
	h.add(&h.Rx, nonneg(d.RxBps))
	h.add(&h.Tx, nonneg(d.TxBps))
	h.add(&h.Read, nonneg(d.ReadBps))
	h.add(&h.Write, nonneg(d.WriteBps))
}

func (h *History) add(dst *[]float64, v float64) {
	s := append(*dst, v)
	if len(s) > histMax {
		s = s[len(s)-histMax:]
	}
	*dst = s
}

func nonneg(v float64) float64 {
	if v < 0 || math.IsNaN(v) {
		return 0
	}
	return v
}
