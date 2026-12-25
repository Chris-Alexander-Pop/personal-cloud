#!/usr/bin/env bash
# Run with sudo on deploy (and optionally laptop after Docker install).
# Usage: sudo ./scripts/enable-docker-builder-gc.sh [10GB|20GB]
set -euo pipefail
KEEP="${1:-20GB}"
DAEMON_JSON="${DAEMON_JSON:-/etc/docker/daemon.json}"

python3 - <<PY
import json, pathlib, sys
path = pathlib.Path("${DAEMON_JSON}")
keep = "${KEEP}"
data = {}
if path.exists():
    data = json.loads(path.read_text() or "{}")
data.setdefault("builder", {}).setdefault("gc", {})
data["builder"]["gc"]["enabled"] = True
data["builder"]["gc"]["defaultKeepStorage"] = keep
path.write_text(json.dumps(data, indent=2) + "\n")
print(f"updated {path} defaultKeepStorage={keep}")
PY

systemctl reload docker 2>/dev/null || systemctl restart docker
echo "Docker builder GC enabled (${KEEP})"
