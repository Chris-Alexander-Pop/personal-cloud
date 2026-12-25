#!/usr/bin/env bash
# Create least-privilege MinIO users from apps/storage/buckets.conf.
# Writes apps/storage/clients.env (chmod 600).
# Existing secrets are kept. Set CREATE_KEYS=1 to rotate every user.
# Set DRY_RUN=1 to print the plan and skip Docker and clients.env.
set -euo pipefail

PC_ROOT="${PC_ROOT:-/opt/personal-cloud}"
APP_DIR="${PC_ROOT}/apps/storage"
ENV_FILE="${APP_DIR}/.env"
OUT_FILE="${APP_DIR}/clients.env"
BUCKETS_FILE="${APP_DIR}/buckets.conf"
CREATE_KEYS="${CREATE_KEYS:-0}"
DRY_RUN="${DRY_RUN:-0}"

if [[ ! -f "${BUCKETS_FILE}" ]]; then
  echo "missing ${BUCKETS_FILE}" >&2
  echo "copy ${APP_DIR}/buckets.example to buckets.conf and list your buckets. That file is gitignored." >&2
  exit 1
fi

declare -a BUCKET_IDS=()
declare -A BUCKET_NAME=()
declare -A BUCKET_QUOTA=()
declare -A BUCKET_ANON=()

id_re='^[a-z][a-z0-9_]{0,31}$'
name_re='^[a-z0-9][a-z0-9-]{1,61}[a-z0-9]$'
quota_re='^[1-9][0-9]*(KiB|MiB|GiB|TiB)$'

lineno=0
while IFS= read -r raw || [[ -n "${raw}" ]]; do
  lineno=$((lineno + 1))
  line="${raw%%#*}"
  # shellcheck disable=SC2086
  read -r -a fields <<< "${line}"
  if [[ ${#fields[@]} -eq 0 ]]; then
    continue
  fi
  if [[ ${#fields[@]} -lt 3 || ${#fields[@]} -gt 4 ]]; then
    echo "${BUCKETS_FILE}:${lineno}: want id, quota, anonymous, and an optional bucket name" >&2
    exit 1
  fi
  id="${fields[0]}"
  quota="${fields[1]}"
  anon="${fields[2]}"
  name="${fields[3]:-${id}}"
  if [[ ! "${id}" =~ ${id_re} ]]; then
    echo "${BUCKETS_FILE}:${lineno}: id must be a lowercase env-var name: ${id}" >&2
    exit 1
  fi
  if [[ -n "${BUCKET_NAME[${id}]+x}" ]]; then
    echo "${BUCKETS_FILE}:${lineno}: duplicate id ${id}" >&2
    exit 1
  fi
  if [[ ! "${name}" =~ ${name_re} ]]; then
    echo "${BUCKETS_FILE}:${lineno}: bucket name must be 3–63 lowercase letters, digits, or hyphens: ${name}" >&2
    exit 1
  fi
  if [[ "${quota}" != "-" && ! "${quota}" =~ ${quota_re} ]]; then
    echo "${BUCKETS_FILE}:${lineno}: quota must be a size like 400GiB, or -: ${quota}" >&2
    exit 1
  fi
  if [[ "${anon}" != "-" && "${anon}" != "none" ]]; then
    echo "${BUCKETS_FILE}:${lineno}: anonymous must be none or -: ${anon}" >&2
    exit 1
  fi
  BUCKET_IDS+=("${id}")
  BUCKET_NAME["${id}"]="${name}"
  BUCKET_QUOTA["${id}"]="${quota}"
  BUCKET_ANON["${id}"]="${anon}"
done <"${BUCKETS_FILE}"

if [[ ${#BUCKET_IDS[@]} -eq 0 ]]; then
  echo "${BUCKETS_FILE} has no buckets" >&2
  exit 1
fi

if [[ "${DRY_RUN}" == "1" ]]; then
  for id in "${BUCKET_IDS[@]}"; do
    echo "bucket id=${id} name=${BUCKET_NAME[${id}]} quota=${BUCKET_QUOTA[${id}]} anonymous=${BUCKET_ANON[${id}]}"
  done
  exit 0
fi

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

for id in "${BUCKET_IDS[@]}"; do
  name="${BUCKET_NAME[${id}]}"
  printf '%s\n' \
    "{\"Version\":\"2012-10-17\",\"Statement\":[{\"Effect\":\"Allow\",\"Action\":[\"s3:*\"],\"Resource\":[\"arn:aws:s3:::${name}\",\"arn:aws:s3:::${name}/*\"]}]}" \
    >"${tmpdir}/storage-${id}.json"
done

mc_sh() {
  docker run --rm --entrypoint=/bin/sh --network storage_internal \
    -e MINIO_ROOT_USER -e MINIO_ROOT_PASSWORD \
    -v "${tmpdir}:/policies:ro" \
    docker.io/minio/mc:latest \
    -c "mc alias set local http://minio:9000 \"\$MINIO_ROOT_USER\" \"\$MINIO_ROOT_PASSWORD\" >/dev/null; $*"
}

for id in "${BUCKET_IDS[@]}"; do
  mc_sh "mc admin policy create local storage-${id} /policies/storage-${id}.json 2>/dev/null || true"
done

for id in "${BUCKET_IDS[@]}"; do
  name="${BUCKET_NAME[${id}]}"
  mc_sh "mc mb --ignore-existing local/${name}"
  if [[ "${BUCKET_ANON[${id}]}" == "none" ]]; then
    mc_sh "mc anonymous set none local/${name}"
  fi
  if [[ "${BUCKET_QUOTA[${id}]}" != "-" ]]; then
    mc_sh "mc quota set local/${name} --size ${BUCKET_QUOTA[${id}]} || true"
  fi
done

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

for id in "${BUCKET_IDS[@]}"; do
  user="svc-${id}"
  if [[ "${CREATE_KEYS}" != "1" && -n "${keep_secret[${id}]:-}" ]]; then
    secret="${keep_secret[${id}]}"
    user="${keep_access[${id}]:-${user}}"
    echo "keeping existing key for ${user}"
  else
    secret="$(openssl rand -hex 24)"
    echo "creating ${user}"
    mc_sh "
      mc admin user remove local ${user} 2>/dev/null || true
      mc admin user add local ${user} ${secret}
    "
  fi
  mc_sh "mc admin policy attach local storage-${id} --user ${user}"
  {
    echo ""
    echo "# bucket: ${BUCKET_NAME[${id}]}"
    echo "${id}_ACCESS_KEY=${user}"
    echo "${id}_SECRET_KEY=${secret}"
  } >>"${OUT_FILE}.new"
done

mv "${OUT_FILE}.new" "${OUT_FILE}"
chmod 600 "${OUT_FILE}"
echo "Wrote ${OUT_FILE} (secrets not printed)"
