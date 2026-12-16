#!/usr/bin/env bash
# buckets.conf parser. No Docker, no MinIO.
set -euo pipefail

root="$(cd "$(dirname "$0")/.." && pwd)"
script="${root}/scripts/storage-service-accounts.sh"
work="$(mktemp -d)"
trap 'rm -rf "${work}"' EXIT

mkdir -p "${work}/apps/storage"
cp "${root}/apps/storage/buckets.example" "${work}/apps/storage/buckets.conf"

plan="$(DRY_RUN=1 PC_ROOT="${work}" bash "${script}")"
grep -qx 'bucket id=cache name=cache quota=50GiB anonymous=-' <<<"${plan}"
grep -qx 'bucket id=backups name=backups quota=100GiB anonymous=-' <<<"${plan}"
grep -qx 'bucket id=incoming name=incoming quota=- anonymous=none' <<<"${plan}"

cat >"${work}/apps/storage/buckets.conf" <<'EOF'
# renamed bucket
cache  400GiB  -  build-cache
EOF
plan="$(DRY_RUN=1 PC_ROOT="${work}" bash "${script}")"
grep -qx 'bucket id=cache name=build-cache quota=400GiB anonymous=-' <<<"${plan}"

reject() {
  local body="$1"
  local label="$2"
  printf '%s\n' "${body}" >"${work}/apps/storage/buckets.conf"
  if DRY_RUN=1 PC_ROOT="${work}" bash "${script}" >/dev/null 2>&1; then
    echo "accepted ${label}" >&2
    exit 1
  fi
}

reject 'Bad 50GiB -' 'uppercase id'
reject 'cache 400 -' 'bare quota'
reject 'cache 50GiB public' 'unknown anonymous'
reject 'cache 50GiB - ../nope' 'path bucket'
reject $'cache 50GiB -\ncache 10GiB -' 'duplicate id'
reject '' 'empty file'
rm -f "${work}/apps/storage/buckets.conf"
if DRY_RUN=1 PC_ROOT="${work}" bash "${script}" >/dev/null 2>&1; then
  echo "missing buckets.conf was accepted" >&2
  exit 1
fi

echo "storage-buckets ok"
