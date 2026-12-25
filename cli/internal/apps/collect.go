package apps

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// collectScript prints a pipe-delimited inventory of compose stacks, routes,
// and containers. Field order is part of the contract Parse implements.
const collectScript = `
set -eu
ROOT="${PC_ROOT:-/opt/personal-cloud}"

clean() {
  printf '%s' "$1" | tr '|\n\r' '/  '
}

host=$(hostname -s 2>/dev/null || hostname 2>/dev/null || echo vm)
printf 'host|%s\n' "$(clean "$host")"

if ! command -v docker >/dev/null 2>&1; then
  echo 'docker is not installed on the VM' >&2
  exit 1
fi

emit_stack() {
  printf 'stack|%s|%s|%s\n' "$(clean "$1")" "$(clean "$2")" "$(clean "$3")"
}

if [ -d "$ROOT/apps" ]; then
  for d in "$ROOT/apps"/*/; do
    [ -d "$d" ] || continue
    name=$(basename "$d")
    compose=""
    for f in compose.yaml compose.yml docker-compose.yml docker-compose.yaml; do
      if [ -f "${d}${f}" ]; then
        compose="${d}${f}"
        break
      fi
    done
    [ -n "$compose" ] || continue
    emit_stack "$name" app "$compose"
  done
fi

if [ -f "$ROOT/platform/docker-compose.yml" ]; then
  emit_stack platform platform "$ROOT/platform/docker-compose.yml"
elif [ -f "$ROOT/platform/compose.yaml" ]; then
  emit_stack platform platform "$ROOT/platform/compose.yaml"
fi

site_exposure() {
  file="$1"
  if grep -q 'tls internal' "$file" 2>/dev/null; then
    printf 'private'
  else
    printf 'public'
  fi
}

if [ -d "$ROOT/platform/caddy/sites" ]; then
  for f in "$ROOT/platform/caddy/sites"/*.caddy; do
    [ -f "$f" ] || continue
    site=$(basename "$f" .caddy)
    [ "$site" = ".gitkeep" ] && continue
    exposure=$(site_exposure "$f")
    awk -v site="$site" -v exposure="$exposure" '
      {
        line=$0
        if (line ~ /^[[:space:]]/) next
        sub(/#.*/, "", line)
        gsub(/^[[:space:]]+|[[:space:]]+$/, "", line)
        if (line == "") next
        if (line ~ /\{/) {
          sub(/[[:space:]]*\{.*/, "", line)
          if (line != "") {
            gsub(/\|/, "/", line)
            printf "route|%s|%s|%s\n", site, line, exposure
          }
        }
      }
    ' "$f"
  done
fi

if [ -d "$ROOT/platform/cloudflared/ingress" ]; then
  for f in "$ROOT/platform/cloudflared/ingress"/*.fragment; do
    [ -f "$f" ] || continue
    site=$(basename "$f" .fragment)
    host=""
    while IFS= read -r line || [ -n "$line" ]; do
      case "$line" in
        hostname=*) host=${line#hostname=} ;;
      esac
    done < "$f"
    [ -n "$host" ] || continue
    printf 'route|%s|%s|cloudflare\n' "$(clean "$site")" "$(clean "$host")"
  done
fi

if docker compose version >/dev/null 2>&1; then
  printf 'composels|'
  docker compose ls -a --format json
  printf '\n'
else
  echo 'docker compose is not available on the VM' >&2
  exit 1
fi

ids=$(docker ps -aq)
if [ -n "$ids" ]; then
  docker inspect $ids --format '{{slice .Name 1}}|{{index .Config.Labels "com.docker.compose.project"}}|{{index .Config.Labels "com.docker.compose.service"}}|{{.State.Status}}|{{if .State.Health}}{{.State.Health.Status}}{{else}}none{{end}}|{{.Config.Image}}|{{.State.StartedAt}}|{{.State.ExitCode}}|{{.RestartCount}}' | sed 's/^/ctr|/'
  docker ps -a --format '{{.Names}}|{{.Ports}}' | sed 's/^/ports|/'
fi
`

// Collector takes one deployment inventory.
type Collector interface {
	Collect(ctx context.Context) (Inventory, error)
}

// SSHCollector runs collectScript on the VM via an SSH config Host alias.
type SSHCollector struct {
	Host string
}

// Collect opens one non-interactive SSH session. The host key must already
// be known; BatchMode refuses password prompts.
func (c SSHCollector) Collect(ctx context.Context) (Inventory, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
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
			return Inventory{}, ctx.Err()
		}
		msg := firstErrLine(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return Inventory{}, fmt.Errorf("ssh %s: %s\ncheck ~/.ssh/config Host %q and that its host key is already known", c.Host, msg, c.Host)
	}
	inv, err := Parse(stdout.String())
	if err != nil {
		return Inventory{}, fmt.Errorf("ssh %s: %w", c.Host, err)
	}
	return inv, nil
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
