#!/usr/bin/env bash
# Render + deploy shared storage MinIO (Tailscale + optional LAN :9100/:9101).
# Usage: sudo -u deploy /opt/personal-cloud/scripts/deploy-storage.sh
set -euo pipefail

PC_ROOT="${PC_ROOT:-/opt/personal-cloud}"
APP_NAME=storage
APP_DIR="${PC_ROOT}/apps/${APP_NAME}"
TEMPLATE="${PC_ROOT}/templates/compose/storage-minio.yaml.tmpl"
ENV_FILE="${APP_DIR}/.env"
DATA_HOST_PATH="${DATA_HOST_PATH:-${PC_ROOT}/data/${APP_NAME}}"

if [[ ! -f "${TEMPLATE}" ]]; then
  echo "missing template: ${TEMPLATE}" >&2
  exit 1
fi

mkdir -p "${APP_DIR}" "${DATA_HOST_PATH}/minio"

if [[ ! -f "${ENV_FILE}" ]]; then
  if [[ -f "${APP_DIR}/.env.example" ]]; then
    cp "${APP_DIR}/.env.example" "${ENV_FILE}"
  else
    cat > "${ENV_FILE}" <<EOF
STORAGE_BIND=100.x.x.x
STORAGE_BIND_LAN=192.168.x.x
MINIO_ROOT_USER=storage
MINIO_ROOT_PASSWORD=$(openssl rand -hex 24)
MINIO_ENDPOINT=http://100.x.x.x:9100
MINIO_ENDPOINT_LAN=http://192.168.x.x:9100
MINIO_REGION=us-east-1
EOF
  fi
  if grep -q 'change-me' "${ENV_FILE}"; then
    pass="$(openssl rand -hex 24)"
    sed -i "s/change-me-long-random/${pass}/" "${ENV_FILE}"
  fi
  chmod 600 "${ENV_FILE}"
  echo "wrote ${ENV_FILE} (chmod 600) — back up the root password"
fi

# shellcheck source=/dev/null
set -a
source "${ENV_FILE}"
set +a

: "${STORAGE_BIND:?set STORAGE_BIND in ${ENV_FILE}}"
: "${MINIO_ROOT_USER:?}"
: "${MINIO_ROOT_PASSWORD:?}"

# Optional LAN bind (Hyper-V VLAN). Never use 0.0.0.0.
STORAGE_BIND_LAN_PORTS=""
if [[ -n "${STORAGE_BIND_LAN:-}" ]]; then
  if [[ "${STORAGE_BIND_LAN}" == "0.0.0.0" || "${STORAGE_BIND_LAN}" == "*" ]]; then
    echo "STORAGE_BIND_LAN must be a specific LAN IP (not 0.0.0.0)" >&2
    exit 1
  fi
  STORAGE_BIND_LAN_PORTS="$(cat <<EOF
      - "${STORAGE_BIND_LAN}:9100:9000"
      - "${STORAGE_BIND_LAN}:9101:9001"
EOF
)"
fi

export APP_NAME DATA_HOST_PATH STORAGE_BIND MINIO_ROOT_USER MINIO_ROOT_PASSWORD STORAGE_BIND_LAN_PORTS

# Bake name/path + optional LAN port lines; leave STORAGE_BIND for compose --env-file.
envsubst '${APP_NAME} ${DATA_HOST_PATH} ${STORAGE_BIND_LAN_PORTS}' < "${TEMPLATE}" > "${APP_DIR}/compose.yaml"

binds="${STORAGE_BIND}"
[[ -n "${STORAGE_BIND_LAN:-}" ]] && binds+=" + ${STORAGE_BIND_LAN}"
echo "Deploying ${APP_NAME} MinIO on ${binds}:9100 (console :9101)"
# MinIO Hub/Quay pulls often need auth now; reuse local tags when present.
if docker compose -f "${APP_DIR}/compose.yaml" --env-file "${ENV_FILE}" pull 2>/dev/null; then
  :
else
  echo "pull skipped/failed — using local minio/minio and minio/mc images if present"
fi
docker compose -f "${APP_DIR}/compose.yaml" --env-file "${ENV_FILE}" up -d --pull never

echo "Waiting for health..."
for i in $(seq 1 30); do
  if curl -fsS "http://${STORAGE_BIND}:9100/minio/health/live" >/dev/null 2>&1; then
    echo "MinIO healthy at http://${STORAGE_BIND}:9100"
    if [[ -n "${STORAGE_BIND_LAN:-}" ]]; then
      if curl -fsS "http://${STORAGE_BIND_LAN}:9100/minio/health/live" >/dev/null 2>&1; then
        echo "MinIO also healthy at http://${STORAGE_BIND_LAN}:9100 (LAN)"
      else
        echo "warn: LAN bind http://${STORAGE_BIND_LAN}:9100 not reachable yet" >&2
      fi
    fi
    docker compose -f "${APP_DIR}/compose.yaml" --env-file "${ENV_FILE}" ps
    exit 0
  fi
  sleep 1
done

echo "MinIO did not become healthy in time; check: docker logs ${APP_NAME}-minio" >&2
exit 1
