#!/usr/bin/env bash
# Create least-privilege MinIO users for buildkit / storage / media / restic / private / torrents.
# Writes /opt/personal-cloud/apps/storage/clients.env (chmod 600).
# Existing secrets are kept. Set CREATE_KEYS=1 to rotate every user.
set -euo pipefail

PC_ROOT="${PC_ROOT:-/opt/personal-cloud}"
APP_DIR="${PC_ROOT}/apps/storage"
ENV_FILE="${APP_DIR}/.env"
OUT_FILE="${APP_DIR}/clients.env"
CREATE_KEYS="${CREATE_KEYS:-0}"

if [[ ! -f "${ENV_FILE}" ]]; then
  echo "missing ${ENV_FILE}; run deploy-storage.sh first" >&2
  exit 1
fi

# shellcheck source=/dev/null
set -a
source "${ENV_FILE}"
set +a

tmpdir="$(mktemp -d)"
trap 'rm -rf "$tmpdir"' EXIT

cat >"${tmpdir}/storage-buildkit.json" <<'EOF'
{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Action":["s3:*"],"Resource":["arn:aws:s3:::buildkit-cache","arn:aws:s3:::buildkit-cache/*"]}]}
EOF
cat >"${tmpdir}/storage-storage.json" <<'EOF'
{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Action":["s3:*"],"Resource":["arn:aws:s3:::storage","arn:aws:s3:::storage/*"]}]}
EOF
cat >"${tmpdir}/storage-media.json" <<'EOF'
{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Action":["s3:*"],"Resource":["arn:aws:s3:::media","arn:aws:s3:::media/*"]}]}
EOF
cat >"${tmpdir}/storage-restic.json" <<'EOF'
{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Action":["s3:*"],"Resource":["arn:aws:s3:::restic","arn:aws:s3:::restic/*"]}]}
EOF
cat >"${tmpdir}/storage-private.json" <<'EOF'
{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Action":["s3:*"],"Resource":["arn:aws:s3:::private","arn:aws:s3:::private/*"]}]}
EOF
cat >"${tmpdir}/storage-torrents.json" <<'EOF'
{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Action":["s3:*"],"Resource":["arn:aws:s3:::torrents","arn:aws:s3:::torrents/*"]}]}
EOF

mc_sh() {
  docker run --rm --entrypoint=/bin/sh --network storage_internal \
    -e MINIO_ROOT_USER -e MINIO_ROOT_PASSWORD \
    -v "${tmpdir}:/policies:ro" \
    docker.io/minio/mc:latest \
    -c "mc alias set local http://minio:9000 \"\$MINIO_ROOT_USER\" \"\$MINIO_ROOT_PASSWORD\" >/dev/null; $*"
}

for pol in storage-buildkit storage-storage storage-media storage-restic storage-private storage-torrents; do
  mc_sh "mc admin policy create local ${pol} /policies/${pol}.json 2>/dev/null || true"
done

mc_sh "mc mb --ignore-existing local/buildkit-cache"
mc_sh "mc mb --ignore-existing local/storage"
mc_sh "mc mb --ignore-existing local/media"
mc_sh "mc mb --ignore-existing local/restic"
mc_sh "mc mb --ignore-existing local/private"
mc_sh "mc mb --ignore-existing local/torrents"
mc_sh "mc anonymous set none local/private"
mc_sh "mc anonymous set none local/torrents"
mc_sh "mc quota set local/buildkit-cache --size 400GiB || true"
mc_sh "mc quota set local/restic --size 200GiB || true"

declare -A keep_access=()
declare -A keep_secret=()
if [[ -f "${OUT_FILE}" ]]; then
  while IFS= read -r line || [[ -n "${line}" ]]; do
    case "${line}" in
      *_ACCESS_KEY=*)
        key="${line%%_ACCESS_KEY=*}"
        keep_access["${key}"]="${line#*=}"
        ;;
      *_SECRET_KEY=*)
        key="${line%%_SECRET_KEY=*}"
        keep_secret["${key}"]="${line#*=}"
        ;;
    esac
  done <"${OUT_FILE}"
fi

umask 077
{
  echo "# Generated $(date -u +%Y-%m-%dT%H:%M:%SZ) — chmod 600; do not commit"
  echo "MINIO_ENDPOINT=${MINIO_ENDPOINT:-http://${STORAGE_BIND}:9100}"
  echo "MINIO_REGION=${MINIO_REGION:-us-east-1}"
} >"${OUT_FILE}.new"

bucket_label() {
  if [[ "$1" == "buildkit" ]]; then
    echo "buildkit-cache"
  else
    echo "$1"
  fi
}

for bucket in buildkit storage media restic private torrents; do
  user="svc-${bucket}"
  policy="storage-${bucket}"
  if [[ "${CREATE_KEYS}" != "1" && -n "${keep_secret[${bucket}]:-}" ]]; then
    secret="${keep_secret[${bucket}]}"
    user="${keep_access[${bucket}]:-${user}}"
    echo "keeping existing key for ${user}"
  else
    secret="$(openssl rand -hex 24)"
    echo "creating ${user}"
    mc_sh "
      mc admin user remove local ${user} 2>/dev/null || true
      mc admin user add local ${user} ${secret}
    "
  fi
  mc_sh "mc admin policy attach local ${policy} --user ${user}"
  {
    echo ""
    echo "# bucket: $(bucket_label "${bucket}")"
    echo "${bucket}_ACCESS_KEY=${user}"
    echo "${bucket}_SECRET_KEY=${secret}"
  } >>"${OUT_FILE}.new"
done

mv "${OUT_FILE}.new" "${OUT_FILE}"
chmod 600 "${OUT_FILE}"
echo "Wrote ${OUT_FILE} (secrets not printed)"
