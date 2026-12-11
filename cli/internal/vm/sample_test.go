package vm

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestParseAndFilter(t *testing.T) {
	s, err := Parse(snapshot(100, 1000, 2000, 0, 0))
	if err != nil {
		t.Fatal(err)
	}
	if s.Host != "cloud" || s.NCPU != 4 {
		t.Fatalf("host/cpu: %+v", s)
	}
	if s.Uptime != 1234567*time.Second {
		t.Fatalf("uptime %s", s.Uptime)
	}
	if s.MemPct() != 50 {
		t.Fatalf("mem pct %v", s.MemPct())
	}
	mounts := presentMounts(s.Mounts)
	if len(mounts) != 2 || mounts[0].Path != "/" || mounts[1].Path != "/boot" {
		t.Fatalf("mounts %+v", mounts)
	}
	ifaces := selectedIfaces(s.Ifaces)
	if len(ifaces) != 1 || ifaces[0].Name != "eth0" {
		t.Fatalf("ifaces %+v", ifaces)
	}
	disks := selectedDisks(s.Disks)
	if len(disks) != 1 || disks[0].Name != "vda" {
		t.Fatalf("disks %+v", disks)
	}
	if len(s.Temps) != 1 || s.Temps[0].MilliC != 54000 {
		t.Fatalf("temps %+v", s.Temps)
	}
}

func TestParseRejectsEmpty(t *testing.T) {
	if _, err := Parse("host|x\n"); err == nil {
		t.Fatal("expected error")
	}
}

func TestDeriveRates(t *testing.T) {
	prev, cur := fixturePair()
	d := Derive(prev, cur)
	if !d.OK || !d.CPUOK {
		t.Fatalf("expected rates: %+v", d)
	}
	if !near(d.CPU, 25) || !near(d.IOWait, 5) {
		t.Fatalf("cpu %v iowait %v", d.CPU, d.IOWait)
	}
	if len(d.Cores) != 2 || !near(d.Cores[0].Pct, 25) || d.Cores[0].ID != "0" {
		t.Fatalf("cores %+v", d.Cores)
	}
	if len(d.Ifaces) != 1 || d.Ifaces[0].Name != "eth0" {
		t.Fatalf("ifaces %+v", d.Ifaces)
	}
	if !near(d.RxBps, 1024*1024) || !near(d.TxBps, 2*1024*1024) {
		t.Fatalf("net rx %v tx %v", d.RxBps, d.TxBps)
	}
	if len(d.Disks) != 1 || d.Disks[0].Name != "vda" {
		t.Fatalf("disks %+v", d.Disks)
	}
	if !near(d.ReadBps, 1024*1024) || !near(d.WriteBps, 25*1024) {
		t.Fatalf("disk read %v write %v", d.ReadBps, d.WriteBps)
	}
}

func TestDeriveRejectsBackwardsClock(t *testing.T) {
	prev, cur := fixturePair()
	if Derive(cur, prev).OK {
		t.Fatal("expected not ok")
	}
}

func TestHistoryCap(t *testing.T) {
	var h History
	for i := 0; i < histMax+10; i++ {
		h.PushSample(float64(i), 0)
	}
	if len(h.Mem) != histMax {
		t.Fatalf("len %d", len(h.Mem))
	}
	if h.Mem[0] != 10 {
		t.Fatalf("oldest %v", h.Mem[0])
	}
}

func TestKeepDiskAndIface(t *testing.T) {
	for _, name := range []string{"nvme0n1", "vda", "sda", "mmcblk0"} {
		if !keepDisk(name) {
			t.Fatalf("kept %s", name)
		}
	}
	for _, name := range []string{"nvme0n1p1", "vda1", "sda2", "loop0", "dm-0", "mmcblk0p1"} {
		if keepDisk(name) {
			t.Fatalf("dropped %s", name)
		}
	}
	if keepIface("lo") || keepIface("veth123") || keepIface("br-abc") || keepIface("docker0") {
		t.Fatal("virtual iface kept")
	}
	if !keepIface("eth0") || !keepIface("tailscale0") {
		t.Fatal("real iface dropped")
	}
}

func TestParseHealthArgs(t *testing.T) {
	f, err := ParseHealthArgs(nil)
	if err != nil || f.Once || f.Interval != 2*time.Second {
		t.Fatalf("%+v %v", f, err)
	}
	f, err = ParseHealthArgs([]string{"--once", "--interval", "1s"})
	if err != nil || !f.Once || f.Interval != time.Second {
		t.Fatalf("%+v %v", f, err)
	}
	f, err = ParseHealthArgs([]string{"--interval=4"})
	if err != nil || f.Interval != 4*time.Second {
		t.Fatalf("%+v %v", f, err)
	}
	if _, err := ParseHealthArgs([]string{"-h"}); !errors.Is(err, ErrHelp) {
		t.Fatal(err)
	}
	if _, err := ParseHealthArgs([]string{"--interval", "100ms"}); err == nil {
		t.Fatal("expected min interval")
	}
	if _, err := ParseHealthArgs([]string{"extra"}); err == nil {
		t.Fatal("expected unexpected arg")
	}
	f, err = ParseHealthArgs([]string{"--host", "deploy-tailscale"})
	if err != nil || f.Host != "deploy-tailscale" {
		t.Fatalf("%+v %v", f, err)
	}
}

func TestSSHHost(t *testing.T) {
	host, err := SSHHost("", "")
	if err != nil || host != DefaultSSH {
		t.Fatalf("default: %q %v", host, err)
	}
	host, err = SSHHost("", "custom")
	if err != nil || host != "custom" {
		t.Fatalf("config: %q %v", host, err)
	}
	host, err = SSHHost("flag", "custom")
	if err != nil || host != "flag" {
		t.Fatalf("flag: %q %v", host, err)
	}
	if _, err := SSHHost("-oEvil", ""); err == nil {
		t.Fatal("expected reject")
	}
}

func TestValidateHost(t *testing.T) {
	if err := ValidateHost("deploy"); err != nil {
		t.Fatal(err)
	}
	if err := ValidateHost("-oProxyCommand=evil"); err == nil {
		t.Fatal("expected reject")
	}
	if err := ValidateHost("de ploy"); err == nil {
		t.Fatal("expected reject")
	}
}

func TestHumanBytes(t *testing.T) {
	if got := humanBytes(1024 * 1024); got != "1.0 MiB" {
		t.Fatalf("%q", got)
	}
	if got := humanRate(2 * 1024 * 1024); got != "2.0 MiB/s" {
		t.Fatalf("%q", got)
	}
	if got := formatUptime(1234567 * time.Second); got != "14d 6h" {
		t.Fatalf("%q", got)
	}
}

func fixturePair() (Sample, Sample) {
	prev, err := Parse(snapshot(100, 1000, 2000, 0, 0))
	if err != nil {
		panic(err)
	}
	cur, err := Parse(snapshot(200, 1000+2*1024*1024, 2000+4*1024*1024, 4096, 100))
	if err != nil {
		panic(err)
	}
	// cur cpu line is rewritten below — snapshot() shares one cpu shape.
	// Rebuild cur counters explicitly so the delta is exact.
	prev.CPU = CPUCounters{Idle: 100}
	cur.CPU = CPUCounters{User: 25, Idle: 170, IOWait: 5}
	prev.Cores = []CoreCounters{{ID: "0", Total: 100, Idle: 80}, {ID: "1", Total: 100, Idle: 80}}
	cur.Cores = []CoreCounters{{ID: "1", Total: 200, Idle: 150, IOWait: 5}, {ID: "0", Total: 200, Idle: 150, IOWait: 5}}
	t0 := time.Unix(1_700_000_000, 0)
	prev.Taken = t0
	cur.Taken = t0.Add(2 * time.Second)
	return prev, cur
}

func snapshot(cpuTotal, rx, tx, readSec, writeSec int) string {
	// cpuTotal is only documentation for the raw line; tests overwrite counters.
	_ = cpuTotal
	return strings.Join([]string{
		"host|cloud",
		"uptime|1234567",
		"ncpu|4",
		"load|0.50|0.25|0.10",
		"cpu|0|0|0|100|0|0|0|0",
		"core|0|100|80|0",
		"core|1|100|80|0",
		"mem|8000000|4000000|1000000|750000",
		"df|/|107374182400|65498251264|41875931136|61",
		"df|/boot|1073741824|104857600|968884224|10",
		"df|/var/lib/docker/overlay2/abc|99999999999|1|1|1",
		"net|lo|10|10",
		"net|eth0|" + itoa(rx) + "|" + itoa(tx),
		"net|vethabc|9|9",
		"disk|loop0|1|1",
		"disk|vda|" + itoa(readSec) + "|" + itoa(writeSec),
		"disk|vda1|3|4",
		"temp|x86_pkg_temp|54000",
		"",
	}, "\n")
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	neg := n < 0
	if neg {
		n = -n
	}
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}

func near(got, want float64) bool {
	d := got - want
	if d < 0 {
		d = -d
	}
	return d < 0.05
}
