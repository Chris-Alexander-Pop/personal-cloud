package vm

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// collectScript prints one pipe-delimited snapshot from a Linux /proc.
// Field order is part of the contract Parse implements.
const collectScript = `
if [ ! -r /proc/stat ]; then
  echo 'missing /proc/stat (Linux only)' >&2
  exit 1
fi
host=$(hostname -s 2>/dev/null || hostname 2>/dev/null || echo vm)
host=${host//|/-}
printf 'host|%s\n' "$host"
awk '{printf "uptime|%d\n", $1}' /proc/uptime
if command -v nproc >/dev/null 2>&1; then
  printf 'ncpu|%s\n' "$(nproc)"
else
  awk '/^processor/ {n++} END {printf "ncpu|%d\n", n+0}' /proc/cpuinfo
fi
awk '{printf "load|%s|%s|%s\n", $1, $2, $3; exit}' /proc/loadavg
awk '
  function total(   i, t) {
    t = 0
    for (i = 2; i <= 9 && i <= NF; i++) t += $i
    return t
  }
  /^cpu / {
    printf "cpu|%d|%d|%d|%d|%d|%d|%d|%d\n", $2+0, $3+0, $4+0, $5+0, $6+0, $7+0, $8+0, $9+0
  }
  /^cpu[0-9]+ / {
    id = $1
    sub(/^cpu/, "", id)
    printf "core|%s|%d|%d|%d\n", id, total(), $5+0, $6+0
  }
' /proc/stat
awk '
  /^MemTotal:/ {t=$2}
  /^MemAvailable:/ {a=$2}
  /^MemFree:/ {f=$2}
  /^Buffers:/ {b=$2}
  /^Cached:/ {c=$2}
  /^SwapTotal:/ {st=$2}
  /^SwapFree:/ {sf=$2}
  END {
    if (a == "") a = f + b + c
    printf "mem|%d|%d|%d|%d\n", t+0, a+0, st+0, sf+0
  }
' /proc/meminfo
if command -v df >/dev/null 2>&1; then
  df -B1 --output=target,size,used,avail,pcent -x tmpfs -x devtmpfs -x squashfs -x overlay -x devfs 2>/dev/null |
  awk 'NR>1 && $1 != "" {
    pct = $NF
    gsub(/%/, "", pct)
    gsub(/[^0-9.]/, "", pct)
    avail = $(NF-1)
    used = $(NF-2)
    size = $(NF-3)
    if (size+0 <= 0) next
    mount = ""
    for (i = 1; i <= NF-4; i++) mount = mount (i > 1 ? " " : "") $i
    gsub(/\|/, "/", mount)
    printf "df|%s|%d|%d|%d|%s\n", mount, size, used, avail, pct+0
  }'
fi
awk 'NR>2 {
  iface = $1
  sub(/:$/, "", iface)
  if (iface == "") next
  printf "net|%s|%d|%d\n", iface, $2+0, $10+0
}' /proc/net/dev
awk '$3 != "" {
  printf "disk|%s|%d|%d\n", $3, $6+0, $10+0
}' /proc/diskstats
for z in /sys/class/thermal/thermal_zone*; do
  [ -r "$z/temp" ] || continue
  typ=$(cat "$z/type" 2>/dev/null || basename "$z")
  typ=${typ//|/-}
  typ=${typ// /_}
  printf 'temp|%s|%s\n' "$typ" "$(cat "$z/temp" 2>/dev/null || echo 0)"
done
`

// Collector takes one absolute sample.
type Collector interface {
	Sample(ctx context.Context) (Sample, error)
}

// SSHCollector runs collectScript on the VM via an SSH config Host alias.
type SSHCollector struct {
	Host string
}

// Sample opens one non-interactive SSH session. The host key must already
// be known; BatchMode refuses password prompts.
func (c SSHCollector) Sample(ctx context.Context) (Sample, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "ssh",
		"-o", "BatchMode=yes",
		"-o", "ConnectTimeout=10",
		c.Host,
		"bash", "-s",
	)
	cmd.Stdin = strings.NewReader(collectScript)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return Sample{}, ctx.Err()
		}
		msg := firstErrLine(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return Sample{}, fmt.Errorf("ssh %s: %s\ncheck ~/.ssh/config Host %q and that its host key is already known", c.Host, msg, c.Host)
	}
	s, err := Parse(stdout.String())
	if err != nil {
		return Sample{}, fmt.Errorf("ssh %s: %w", c.Host, err)
	}
	return s, nil
}

func firstErrLine(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if i := strings.IndexAny(s, "\n\r"); i >= 0 {
		s = s[:i]
	}
	s = strings.TrimSpace(s)
	if len(s) > 240 {
		s = s[:240] + "…"
	}
	return s
}
