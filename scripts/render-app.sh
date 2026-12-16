#!/usr/bin/env bash
# Render compose + Caddy site for an app. Called from Woodpecker ship pipeline.
set -euo pipefail

die() {
  echo "$*" >&2
  exit 1
}

reject_breakout() {
  local name="$1" val="$2"
  if [[ "$val" == *$'\n'* || "$val" == *$'\r'* ]]; then
    die "${name} contains a newline"
  fi
}

valid_port() {
  local p="$1"
  [[ "$p" =~ ^[1-9][0-9]{0,4}$ ]] || return 1
  (( p >= 1 && p <= 65535 )) || return 1
}

valid_data_dir() {
  local p="$1" rest seg
  [[ "$p" =~ ^/([A-Za-z0-9._-]+)(/[A-Za-z0-9._-]+)*$ ]] || return 1
  rest="${p#/}"
  while [[ -n "$rest" ]]; do
    seg="${rest%%/*}"
    [[ -n "$seg" && "$seg" != "." && "$seg" != ".." ]] || return 1
    if [[ "$rest" == */* ]]; then
      rest="${rest#*/}"
    else
      rest=""
    fi
  done
}

valid_env_value() {
  local s="$1" rest name
  [[ "$s" != *$'\n'* && "$s" != *$'\r'* && "$s" != *$'\t'* ]] || return 1
  [[ "$s" != *'"'* && "$s" != *\\* && "$s" != *'`'* && "$s" != *'$('* ]] || return 1
  [[ "$s" =~ ^[\ -~]*$ ]] || return 1
  rest="$s"
  while [[ "$rest" == *'$'* ]]; do
    rest="${rest#*$}"
    [[ "$rest" == '{'* ]] || return 1
    name="${rest#\{}"
    name="${name%%\}*}"
    [[ "$name" =~ ^[A-Za-z_][A-Za-z0-9_]{0,127}$ ]] || return 1
    rest="${rest#*"$name"}"
    [[ "$rest" == '}'* ]] || return 1
    rest="${rest#\}}"
  done
}

extract_json_strings() {
  local s="$1"
  local -n _dest="$2"
  local val c=""
  _dest=()
  while [[ -n "$s" ]]; do
    case "$s" in
      \"*)
        s="${s:1}"
        val=""
        c=""
        while [[ -n "$s" ]]; do
          c="${s:0:1}"
          s="${s:1}"
          if [[ "$c" == '\' ]]; then
            die "database JSON must not escape characters"
          fi
          if [[ "$c" == '"' ]]; then
            break
          fi
          val+="$c"
        done
        if [[ "$c" != '"' ]]; then
          die "unterminated string in database JSON"
        fi
        _dest+=("$val")
        ;;
      *)
        s="${s:1}"
        ;;
    esac
  done
}

build_command_yaml() {
  local json="${1-}"
  local -a parts=()
  local i line
  if [[ -z "$json" || "$json" == "[]" ]]; then
    return 0
  fi
  reject_breakout "DB_COMMAND_JSON" "$json"
  if [[ "$json" == '['* ]]; then
    [[ "$json" =~ ^\[\"[^\"\\]*\"(,\"[^\"\\]*\")*\]$ ]] || die "DB_COMMAND_JSON is not a flat JSON array"
    extract_json_strings "$json" parts
    line="    command: ["
    for i in "${!parts[@]}"; do
      [[ "${parts[$i]}" =~ ^[A-Za-z0-9_./:@=+,~-]+$ ]] || die "database command argument is not allowed"
      if (( i > 0 )); then
        line+=", "
      fi
      line+="\"${parts[$i]}\""
    done
    line+="]"
    printf '%s\n' "$line"
  elif [[ "$json" == '"'* ]]; then
    [[ "$json" =~ ^\"[^\"\\]*\"$ ]] || die "DB_COMMAND_JSON is not a JSON string"
    extract_json_strings "$json" parts
    [[ ${#parts[@]} -eq 1 ]] || die "DB_COMMAND_JSON string is invalid"
    [[ "${parts[0]}" =~ ^[A-Za-z0-9_\ ./:@=+,~-]+$ ]] || die "database command is not allowed"
    printf '    command: "%s"\n' "${parts[0]}"
  else
    die "DB_COMMAND_JSON must be a JSON string or array"
  fi
}

build_env_lines() {
  local json="${1-}"
  local -a parts=()
  local i key val
  if [[ -z "$json" || "$json" == "{}" ]]; then
    return 0
  fi
  reject_breakout "DB_ENV_JSON" "$json"
  [[ "$json" =~ ^\{\"[^\"]*\":\"[^\"]*\"(,\"[^\"]*\":\"[^\"]*\")*\}$ ]] || die "DB_ENV_JSON is not a flat JSON object"
  extract_json_strings "$json" parts
  if (( ${#parts[@]} % 2 != 0 )); then
    die "DB_ENV_JSON is not a flat object"
  fi
  for ((i = 0; i < ${#parts[@]}; i += 2)); do
    key="${parts[$i]}"
    val="${parts[$((i + 1))]}"
    [[ "$key" =~ ^[A-Za-z_][A-Za-z0-9_]{0,127}$ ]] || die "database env key is not allowed"
    valid_env_value "$val" || die "database env ${key} is not allowed"
    printf '      %s: "%s"\n' "$key" "$val"
  done
}

expand_postgres_password() {
  local s="$1" pw="$2" token='${POSTGRES_PASSWORD}' out=""
  while [[ "$s" == *"$token"* ]]; do
    out+="${s%%"$token"*}${pw}"
    s="${s#*"$token"}"
  done
  printf '%s' "${out}${s}"
}

render_url_value() {
  local url="$1"
  local plain_re='^[A-Za-z0-9:/@._~?&=+${}-]+$'
  if [[ "$url" == *$'\n'* || "$url" == *'"'* || "$url" == *\\* ]]; then
    die "database URL is not safe to render"
  fi
  if [[ "$url" =~ $plain_re ]]; then
    printf '%s' "$url"
  else
    printf '"%s"' "$url"
  fi
}

prepare_database() {
  local field
  DB_IMAGE="${DB_IMAGE-}"
  DB_SERVICE="${DB_SERVICE-}"
  DB_PORT="${DB_PORT-}"
  DB_USER="${DB_USER-}"
  DB_NAME="${DB_NAME-}"
  DB_DATA_DIR="${DB_DATA_DIR-}"
  DB_ENV_JSON="${DB_ENV_JSON-}"
  DB_COMMAND_JSON="${DB_COMMAND_JSON-}"
  DB_HEALTHCHECK="${DB_HEALTHCHECK-}"
  DB_URL_ENV="${DB_URL_ENV-}"
  DB_URL_TEMPLATE="${DB_URL_TEMPLATE-}"
  for field in DB_IMAGE DB_SERVICE DB_PORT DB_USER DB_NAME DB_DATA_DIR DB_ENV_JSON DB_COMMAND_JSON DB_HEALTHCHECK DB_URL_ENV DB_URL_TEMPLATE; do
    reject_breakout "$field" "${!field}"
  done

  if [[ "$COMPOSE_TEMPLATE" == "with-postgres" ]]; then
    DB_IMAGE="${DB_IMAGE:-postgres:16-alpine}"
    DB_SERVICE="${DB_SERVICE:-postgres}"
    DB_PORT="${DB_PORT:-5432}"
    DB_USER="${DB_USER:-app}"
    DB_NAME="${DB_NAME:-app}"
    DB_DATA_DIR="${DB_DATA_DIR:-/var/lib/postgresql/data}"
    DB_HEALTHCHECK="${DB_HEALTHCHECK:-pg_isready -U ${DB_USER}}"
    DB_URL_ENV="${DB_URL_ENV:-DATABASE_URL}"
    if [[ -z "$DB_URL_TEMPLATE" ]]; then
      DB_URL_TEMPLATE="postgres://${DB_USER}:"'${POSTGRES_PASSWORD}'"@${DB_SERVICE}:${DB_PORT}/${DB_NAME}"
    fi
  else
    [[ -n "$DB_IMAGE" ]] || die "with-db requires DB_IMAGE"
    DB_SERVICE="${DB_SERVICE:-db}"
    DB_USER="${DB_USER:-app}"
    DB_NAME="${DB_NAME:-app}"
    DB_DATA_DIR="${DB_DATA_DIR:-/var/lib/postgresql/data}"
    if [[ -n "$DB_URL_TEMPLATE" && -z "$DB_URL_ENV" ]]; then
      DB_URL_ENV="DATABASE_URL"
    fi
    if [[ -n "$DB_URL_ENV" && -z "$DB_URL_TEMPLATE" ]]; then
      die "DB_URL_ENV is set without DB_URL_TEMPLATE"
    fi
  fi

  [[ "$DB_IMAGE" =~ ^[a-z0-9]([a-z0-9._-]*[a-z0-9])?(/[a-z0-9]([a-z0-9._-]*[a-z0-9])?)*(:[A-Za-z0-9_][A-Za-z0-9_.-]{0,127})?(@sha256:[a-f0-9]{64})?$ ]] || die "invalid DB_IMAGE"
  [[ "$DB_IMAGE" != *'..'* ]] || die "invalid DB_IMAGE"
  [[ "$DB_SERVICE" =~ ^[A-Za-z0-9][A-Za-z0-9_-]{0,62}$ ]] || die "invalid DB_SERVICE"
  [[ "$DB_SERVICE" != "server" ]] || die "DB_SERVICE must not be server"
  if [[ -n "$DB_PORT" ]]; then
    valid_port "$DB_PORT" || die "invalid DB_PORT"
  elif [[ "$COMPOSE_TEMPLATE" == "with-postgres" ]]; then
    die "with-postgres requires DB_PORT"
  fi
  [[ "$DB_USER" =~ ^[A-Za-z_][A-Za-z0-9_]{0,62}$ ]] || die "invalid DB_USER"
  [[ "$DB_NAME" =~ ^[A-Za-z_][A-Za-z0-9_]{0,62}$ ]] || die "invalid DB_NAME"
  valid_data_dir "$DB_DATA_DIR" || die "invalid DB_DATA_DIR"
  if [[ -n "$DB_HEALTHCHECK" ]]; then
    [[ "$DB_HEALTHCHECK" =~ ^[A-Za-z0-9_\ ./:@=|+-]+$ ]] || die "invalid DB_HEALTHCHECK"
  elif [[ "$COMPOSE_TEMPLATE" == "with-postgres" ]]; then
    die "with-postgres requires DB_HEALTHCHECK"
  fi
  if [[ -n "$DB_URL_ENV" ]]; then
    [[ "$DB_URL_ENV" =~ ^[A-Za-z_][A-Za-z0-9_]{0,127}$ ]] || die "invalid DB_URL_ENV"
  fi
  if [[ -n "$DB_URL_TEMPLATE" ]]; then
    valid_env_value "$DB_URL_TEMPLATE" || die "invalid DB_URL_TEMPLATE"
    [[ "$DB_URL_TEMPLATE" != *' '* ]] || die "invalid DB_URL_TEMPLATE"
  fi
  if [[ "$COMPOSE_TEMPLATE" == "with-postgres" && -n "$DB_ENV_JSON" && "$DB_ENV_JSON" != "{}" ]]; then
    if [[ "$DB_ENV_JSON" == *'"POSTGRES_USER":'* || "$DB_ENV_JSON" == *'"POSTGRES_PASSWORD":'* || "$DB_ENV_JSON" == *'"POSTGRES_DB":'* ]]; then
      die "database env duplicates POSTGRES_USER, POSTGRES_PASSWORD, or POSTGRES_DB"
    fi
  fi

  local rendered env_lines
  rendered="$(expand_postgres_password "$DB_URL_TEMPLATE" "$POSTGRES_PASSWORD")" || exit 1
  DB_URL_RENDERED="$(render_url_value "$rendered")" || exit 1
  # Command substitution drops trailing newlines. Put the line break back
  # so the next template line stays on its own line.
  DB_COMMAND_YAML="$(build_command_yaml "$DB_COMMAND_JSON")" || exit 1
  if [[ -n "$DB_COMMAND_YAML" ]]; then
    DB_COMMAND_YAML="${DB_COMMAND_YAML}"$'\n'
  fi
  env_lines="$(build_env_lines "$DB_ENV_JSON")" || exit 1
  DB_ENV_YAML=""
  DB_SERVER_URL_YAML=""
  DB_HEALTHCHECK_YAML=""
  DB_DEPENDS_CONDITION="service_started"
  if [[ "$COMPOSE_TEMPLATE" == "with-postgres" ]]; then
    if [[ -n "$env_lines" ]]; then
      DB_ENV_YAML="${env_lines}"$'\n'
    fi
  else
    if [[ -n "$env_lines" ]]; then
      DB_ENV_YAML=$'    environment:\n'"${env_lines}"$'\n'
    fi
    if [[ -n "$DB_HEALTHCHECK" ]]; then
      DB_HEALTHCHECK_YAML="$(printf '    healthcheck:\n      test: ["CMD-SHELL", "%s"]\n      interval: 5s\n      timeout: 5s\n      retries: 5' "$DB_HEALTHCHECK")"
      DB_HEALTHCHECK_YAML="${DB_HEALTHCHECK_YAML}"$'\n'
      DB_DEPENDS_CONDITION="service_healthy"
    fi
    if [[ -n "$DB_URL_ENV" ]]; then
      DB_SERVER_URL_YAML="      ${DB_URL_ENV}: ${DB_URL_RENDERED}"$'\n'
    fi
  fi

  export DB_IMAGE DB_SERVICE DB_PORT DB_USER DB_NAME DB_DATA_DIR DB_HEALTHCHECK
  export DB_URL_ENV DB_URL_RENDERED DB_COMMAND_YAML DB_ENV_YAML
  export DB_SERVER_URL_YAML DB_HEALTHCHECK_YAML DB_DEPENDS_CONDITION
}

: "${APP_NAME:?}"
: "${IMAGE:?}"
: "${IMAGE_TAG:?}"
: "${SERVICE_CONTAINER:?}"
: "${SERVICE_PORT:?}"
: "${EXPOSURE:?}"
: "${ROUTE_HOST:?}"
: "${COMPOSE_TEMPLATE:=default}"

PC_ROOT="${PC_ROOT:-/opt/personal-cloud}"
TEMPLATE_ROOT="${TEMPLATE_ROOT:-${PC_ROOT}/templates}"
APP_DIR="${PC_ROOT}/apps/${APP_NAME}"
COMPOSE_TEMPLATE_FILE="${TEMPLATE_ROOT}/compose/${COMPOSE_TEMPLATE}.yaml.tmpl"
CADDY_SITES="${PC_ROOT}/platform/caddy/sites"

if [[ ! -f "${COMPOSE_TEMPLATE_FILE}" ]]; then
  echo "Unknown compose template: ${COMPOSE_TEMPLATE}" >&2
  exit 1
fi

mkdir -p "${APP_DIR}" "${CADDY_SITES}" "${PC_ROOT}/platform/cloudflared/ingress"

export APP_NAME IMAGE IMAGE_TAG SERVICE_CONTAINER SERVICE_PORT
# Pipeline IMAGE / IMAGE_TAG must win; app .env often has IMAGE_TAG=latest from a prior ship.
# Database fields come from the pipeline too. An app .env must not retarget the sidecar.
SHIP_IMAGE="$IMAGE"
SHIP_IMAGE_TAG="$IMAGE_TAG"
SHIP_DB_IMAGE="${DB_IMAGE-}"
SHIP_DB_SERVICE="${DB_SERVICE-}"
SHIP_DB_PORT="${DB_PORT-}"
SHIP_DB_USER="${DB_USER-}"
SHIP_DB_NAME="${DB_NAME-}"
SHIP_DB_DATA_DIR="${DB_DATA_DIR-}"
SHIP_DB_ENV_JSON="${DB_ENV_JSON-}"
SHIP_DB_COMMAND_JSON="${DB_COMMAND_JSON-}"
SHIP_DB_HEALTHCHECK="${DB_HEALTHCHECK-}"
SHIP_DB_URL_ENV="${DB_URL_ENV-}"
SHIP_DB_URL_TEMPLATE="${DB_URL_TEMPLATE-}"

# POSTGRES_PASSWORD for with-postgres template (from env file if present)
ENV_FILE="${COMPOSE_ENV_FILE:-${APP_DIR}/.env}"
if [[ -f "${ENV_FILE}" ]]; then
  set -a
  # shellcheck source=/dev/null
  source "${ENV_FILE}"
  set +a
fi
IMAGE="$SHIP_IMAGE"
IMAGE_TAG="$SHIP_IMAGE_TAG"
DB_IMAGE="$SHIP_DB_IMAGE"
DB_SERVICE="$SHIP_DB_SERVICE"
DB_PORT="$SHIP_DB_PORT"
DB_USER="$SHIP_DB_USER"
DB_NAME="$SHIP_DB_NAME"
DB_DATA_DIR="$SHIP_DB_DATA_DIR"
DB_ENV_JSON="$SHIP_DB_ENV_JSON"
DB_COMMAND_JSON="$SHIP_DB_COMMAND_JSON"
DB_HEALTHCHECK="$SHIP_DB_HEALTHCHECK"
DB_URL_ENV="$SHIP_DB_URL_ENV"
DB_URL_TEMPLATE="$SHIP_DB_URL_TEMPLATE"
export IMAGE IMAGE_TAG
export POSTGRES_PASSWORD="${POSTGRES_PASSWORD:-change-me}"
export MEDIA_HOST_PATH="${MEDIA_HOST_PATH:-/opt/personal-cloud/data/${APP_NAME}/media}"
export MEDIA_CONTAINER_PATH="${MEDIA_CONTAINER_PATH:-${MEDIA_ROOT:-/media}}"
export DATA_HOST_PATH="${DATA_HOST_PATH:-/opt/personal-cloud/data/${APP_NAME}}"

mkdir -p "${DATA_HOST_PATH}"

SUBST_VARS='${APP_NAME} ${IMAGE} ${IMAGE_TAG} ${SERVICE_CONTAINER} ${SERVICE_PORT} ${POSTGRES_PASSWORD} ${MEDIA_HOST_PATH} ${MEDIA_CONTAINER_PATH} ${DATA_HOST_PATH}'
if [[ "$COMPOSE_TEMPLATE" == "with-postgres" || "$COMPOSE_TEMPLATE" == "with-db" ]]; then
  prepare_database
  SUBST_VARS+=' ${DB_SERVICE} ${DB_IMAGE} ${DB_COMMAND_YAML} ${DB_USER} ${DB_NAME} ${DB_ENV_YAML} ${DB_DATA_DIR} ${DB_HEALTHCHECK} ${DB_URL_ENV} ${DB_URL_RENDERED} ${DB_SERVER_URL_YAML} ${DB_HEALTHCHECK_YAML} ${DB_DEPENDS_CONDITION}'
fi

echo "Rendering compose -> ${APP_DIR}/compose.yaml"
envsubst "$SUBST_VARS" < "${COMPOSE_TEMPLATE_FILE}" > "${APP_DIR}/compose.yaml"

if [[ "$COMPOSE_TEMPLATE" == "with-postgres" || "$COMPOSE_TEMPLATE" == "with-db" ]]; then
  if grep -Eq '^    ports:|^    network_mode:' "${APP_DIR}/compose.yaml"; then
    die "refusing to publish a host port or host network for ${COMPOSE_TEMPLATE}"
  fi
fi

# Host-network apps bind on the VM; Caddy (bridge) reaches them via host gateway.
PROXY_UPSTREAM="${SERVICE_CONTAINER}:${SERVICE_PORT}"
case "${COMPOSE_TEMPLATE}" in
  host-network|with-data-volume-host)
    PROXY_UPSTREAM="${DOCKER_HOST_GATEWAY:-host.docker.internal}:${SERVICE_PORT}"
    echo "Host-network template: Caddy upstream ${PROXY_UPSTREAM}"
    ;;
esac

SITE_FILE="${CADDY_SITES}/${APP_NAME}.caddy"
echo "Rendering Caddy site -> ${SITE_FILE}"

# Tunnel ingress is opt-in. Any other exposure drops this app's fragment
# so a hostname cannot stay published after you switch it back.
ORIGIN_PROTOCOL="$(printf '%s' "${ORIGIN_PROTOCOL:-http}" | tr '[:upper:]' '[:lower:]')"
ROUTE_HOST="$(printf '%s' "${ROUTE_HOST}" | tr '[:upper:]' '[:lower:]')"
FRAGMENT="${PC_ROOT}/platform/cloudflared/ingress/${APP_NAME}.fragment"
if [[ "${EXPOSURE}" == "cloudflare" ]]; then
  if [[ ! "${APP_NAME}" =~ ^[a-z0-9][a-z0-9-]{0,62}$ ]]; then
    echo "APP_NAME is not a safe tunnel fragment name: ${APP_NAME}" >&2
    exit 1
  fi
  if [[ ! "${SERVICE_CONTAINER}" =~ ^[a-z0-9][a-z0-9-]{0,62}$ ]]; then
    echo "SERVICE_CONTAINER is not a safe tunnel upstream: ${SERVICE_CONTAINER}" >&2
    exit 1
  fi
  # with-postgres and with-db are allowed: the database is internal-only.
  case "${COMPOSE_TEMPLATE}" in
    host-network|with-data-volume-host|with-minio|storage-minio|with-music-stack|with-git-server)
      echo "compose template ${COMPOSE_TEMPLATE} listens on the VM and cannot use exposure cloudflare" >&2
      exit 1
      ;;
  esac
  case "${ORIGIN_PROTOCOL}" in
    http|http2) ;;
    *)
      echo "ORIGIN_PROTOCOL must be http or http2, got ${ORIGIN_PROTOCOL}" >&2
      exit 1
      ;;
  esac
  printf 'hostname=%s\nupstream=%s:%s\norigin=%s\n' \
    "${ROUTE_HOST}" "${SERVICE_CONTAINER}" "${SERVICE_PORT}" "${ORIGIN_PROTOCOL}" \
    > "${FRAGMENT}.tmp"
  mv "${FRAGMENT}.tmp" "${FRAGMENT}"
  rm -f "${SITE_FILE}"
  echo "cloudflare: ${ROUTE_HOST} is tunnel-only (no public Caddy site, no host port)"
elif [[ "${COMPOSE_TEMPLATE}" == "storage-minio" ]]; then
  rm -f "${FRAGMENT}" "${SITE_FILE}"
  echo "storage-minio: skipped Caddy site"
else
  rm -f "${FRAGMENT}"
fi

if [[ "${EXPOSURE}" == "cloudflare" || "${COMPOSE_TEMPLATE}" == "storage-minio" ]]; then
  bash "${PC_ROOT}/scripts/render-cloudflared.sh"
  echo "Provision complete for ${APP_NAME}"
  exit 0
fi

TLS_LINE=""
if [[ "${EXPOSURE}" == "private" ]]; then
  TLS_LINE=$'\n\ttls internal'
fi

if [[ "${COMPOSE_TEMPLATE}" == "with-git-server" ]]; then
  cat > "${SITE_FILE}" <<EOF
# ${APP_NAME} — git smart HTTP (large pushes, no idle timeout)
${ROUTE_HOST} {${TLS_LINE}
	request_body {
		max_size 0
	}
	reverse_proxy ${PROXY_UPSTREAM} {
		flush_interval -1
		transport http {
			read_timeout 0
			write_timeout 0
		}
	}
}
EOF
elif [[ "${EXPOSURE}" == "private" ]]; then
  cat > "${SITE_FILE}" <<EOF
# ${APP_NAME} — Tailscale / private (tls internal)
${ROUTE_HOST} {
	tls internal
	reverse_proxy ${PROXY_UPSTREAM}
}
EOF
else
  cat > "${SITE_FILE}" <<EOF
# ${APP_NAME} — public
${ROUTE_HOST} {
	reverse_proxy ${PROXY_UPSTREAM}
}
EOF
fi

bash "${PC_ROOT}/scripts/render-cloudflared.sh"
echo "Provision complete for ${APP_NAME}"
