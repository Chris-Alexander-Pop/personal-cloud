package vm

import (
	"bytes"
	"os"
	"os/exec"
	"testing"
	"time"
)

func TestCollectScriptOnLinux(t *testing.T) {
	if _, err := os.Stat("/proc/stat"); err != nil {
		t.Skip("no /proc")
	}
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no bash")
	}
	first := runScript(t)
	s1, err := Parse(first)
	if err != nil {
		t.Fatalf("parse: %v\n%s", err, first)
	}
	if s1.MemTotal == 0 || s1.NCPU < 1 || len(s1.Cores) == 0 {
		t.Fatalf("incomplete sample: %+v\n%s", s1, first)
	}
	time.Sleep(200 * time.Millisecond)
	second := runScript(t)
	s2, err := Parse(second)
	if err != nil {
		t.Fatalf("parse2: %v\n%s", err, second)
	}
	s1.Taken = time.Now().Add(-200 * time.Millisecond)
	s2.Taken = time.Now()
	d := Derive(s1, s2)
	if !d.OK {
		t.Fatal("expected a positive interval")
	}
	if d.CPUOK && (d.CPU < 0 || d.CPU > 100) {
		t.Fatalf("cpu %v", d.CPU)
	}
	if s2.MemPct() < 0 || s2.MemPct() > 100 {
		t.Fatalf("mem %v", s2.MemPct())
	}
}

func runScript(t *testing.T) string {
	t.Helper()
	cmd := exec.Command("bash", "-s")
	cmd.Stdin = bytes.NewBufferString(collectScript)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("script: %v\n%s", err, stderr.String())
	}
	return stdout.String()
}
