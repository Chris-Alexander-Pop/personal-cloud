#!/usr/bin/env bash
# Arch laptop: install Docker Engine + buildx with 10GB BuildKit GC.
# Usage: sudo bash /home/chris/Engineering/personal-cloud/scripts/install-laptop-docker.sh
set -euo pipefail

pacman -S --needed --noconfirm docker docker-buildx docker-compose

python3 - <<'PY'
import json, pathlib
path = pathlib.Path("/etc/docker/daemon.json")
data = {}
if path.exists():
    data = json.loads(path.read_text() or "{}")
data.setdefault("log-driver", "json-file")
data.setdefault("log-opts", {"max-size": "10m", "max-file": "3"})
data.setdefault("builder", {}).setdefault("gc", {})
data["builder"]["gc"]["enabled"] = True
data["builder"]["gc"]["defaultKeepStorage"] = "10GB"
path.write_text(json.dumps(data, indent=2) + "\n")
print("wrote", path)
PY

systemctl enable --now docker
usermod -aG docker "${SUDO_USER:-chris}"
echo "Docker installed. Log out/in (or newgrp docker), then:"
echo "  source ~/.config/pc/buildkit-minio.env"
echo "  docker-build-s3cache -t demo:dev ."
