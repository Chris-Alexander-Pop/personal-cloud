#!/usr/bin/env bash
# Build the locally-managed cloudflared config from ingress/*.fragment.
#
# A fragment is three lines written by render-app.sh:
#   hostname=relay.example.com
#   upstream=container:port
#   origin=http|http2
# Nothing from a fragment is copied into YAML until it matches a strict
# pattern. The catch-all is 404. warp-routing stays off.
set -euo pipefail

PC_ROOT="${PC_ROOT:-/opt/personal-cloud}"
CF_DIR="${PC_ROOT}/platform/cloudflared"
INGRESS="${CF_DIR}/ingress"
SITES="${CF_DIR}/sites"
CONFIG="${CF_DIR}/config.yml"
TUNNEL_ENV="${CF_DIR}/tunnel.env"
CRED="${CF_DIR}/credentials.json"

mkdir -p "${INGRESS}" "${SITES}"

host_ok() {
  [[ "$1" =~ ^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)+$ ]]
}

upstream_ok() {
  [[ "$1" =~ ^[a-z0-9][a-z0-9-]{0,62}:([0-9]{1,5})$ ]] || return 1
  local port="${BASH_REMATCH[1]}"
  (( port >= 1 && port <= 65535 ))
}

name_ok() {
  [[ "$1" =~ ^[a-z0-9][a-z0-9-]{0,62}$ ]]
}

uuid_ok() {
  [[ "$1" =~ ^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$ ]]
}

read_tunnel_id() {
  local line id=""
  [[ -f "${TUNNEL_ENV}" ]] || return 0
  while IFS= read -r line || [[ -n "${line}" ]]; do
    case "${line}" in
      TUNNEL_ID=*) id="${line#TUNNEL_ID=}" ;;
    esac
  done < "${TUNNEL_ENV}"
  id="${id//$'\r'/}"
  id="${id// /}"
  printf '%s' "${id}"
}

# Parse every fragment before writing, so a bad file cannot half-update the tunnel.
work="$(mktemp -d)"
trap 'rm -rf "${work}"' EXIT
hosts=""

shopt -s nullglob
for fragment in "${INGRESS}"/*.fragment; do
  app="$(basename "${fragment}" .fragment)"
  if ! name_ok "${app}"; then
    echo "tunnel fragment name is not a safe token: ${app}" >&2
    exit 1
  fi
  hostname=""
  upstream=""
  origin=""
  while IFS= read -r line || [[ -n "${line}" ]]; do
    line="${line//$'\r'/}"
    [[ -z "${line}" || "${line}" == \#* ]] && continue
    if [[ "${line}" != *=* ]]; then
      echo "bad line in ${fragment}" >&2
      exit 1
    fi
    key="${line%%=*}"
    value="${line#*=}"
    case "${key}" in
      hostname)
        [[ -z "${hostname}" ]] || { echo "duplicate hostname key in ${fragment}" >&2; exit 1; }
        hostname="${value}"
        ;;
      upstream)
        [[ -z "${upstream}" ]] || { echo "duplicate upstream key in ${fragment}" >&2; exit 1; }
        upstream="${value}"
        ;;
      origin)
        [[ -z "${origin}" ]] || { echo "duplicate origin key in ${fragment}" >&2; exit 1; }
        origin="${value}"
        ;;
      *)
        echo "unknown key ${key} in ${fragment}" >&2
        exit 1
        ;;
    esac
  done < "${fragment}"
  if [[ -z "${hostname}" || -z "${upstream}" || -z "${origin}" ]]; then
    echo "fragment ${fragment} needs hostname, upstream, and origin" >&2
    exit 1
  fi
  if ! host_ok "${hostname}"; then
    echo "hostname is not an exact DNS name (no wildcard): ${hostname}" >&2
    exit 1
  fi
  if ! upstream_ok "${upstream}"; then
    echo "upstream is not container:port : ${upstream}" >&2
    exit 1
  fi
  if [[ "${origin}" != "http" && "${origin}" != "http2" ]]; then
    echo "origin must be http or http2 in ${fragment}" >&2
    exit 1
  fi
  if printf '%s\n' "${hosts}" | grep -Fxq "${hostname}"; then
    echo "two apps claim ${hostname}" >&2
    exit 1
  fi
  hosts="${hosts}${hostname}"$'\n'
  printf '%s\n%s\n%s\n' "${hostname}" "${upstream}" "${origin}" > "${work}/${app}.rule"
done

keep=$'00-empty.caddy\n'
rules=""
for rule in "${work}"/*.rule; do
  [[ -f "${rule}" ]] || continue
  app="$(basename "${rule}" .rule)"
  mapfile -t fields < "${rule}"
  hostname="${fields[0]}"
  upstream="${fields[1]}"
  origin="${fields[2]}"
  if [[ "${origin}" == "http2" ]]; then
    # gRPC needs TLS + h2 on the origin. tunnel-origin is only on the
    # docker edge network and publishes no host port.
    rules="${rules}  - hostname: ${hostname}
    service: https://tunnel-origin:8443
    originRequest:
      originServerName: ${hostname}
      httpHostHeader: ${hostname}
      http2Origin: true
      caPool: /caddy-pki/caddy/pki/authorities/local/root.crt
      connectTimeout: 10s
      keepAliveTimeout: 90s
      tcpKeepAlive: 30s
      noHappyEyeballs: true
"
    cat > "${SITES}/${app}.caddy.tmp" <<EOF
# ${app} — private TLS hop for gRPC. Not published on the host.
${hostname} {
	tls internal
	reverse_proxy http://${upstream} {
		flush_interval -1
		transport http {
			versions h2c
			read_timeout 0
			write_timeout 0
		}
	}
}
EOF
    mv "${SITES}/${app}.caddy.tmp" "${SITES}/${app}.caddy"
    keep="${keep}${app}.caddy"$'\n'
  else
    rules="${rules}  - hostname: ${hostname}
    service: http://${upstream}
    originRequest:
      connectTimeout: 10s
      noHappyEyeballs: true
"
    rm -f "${SITES}/${app}.caddy"
  fi
done

for site in "${SITES}"/*.caddy; do
  base="$(basename "${site}")"
  if ! printf '%s\n' "${keep}" | grep -Fxq "${base}"; then
    rm -f "${site}"
  fi
done

tunnel_id="$(read_tunnel_id)"
if [[ -z "${tunnel_id}" || ! -f "${CRED}" ]]; then
  echo "cloudflared: ingress fragments are updated, but config.yml was not written."
  echo "cloudflared: add platform/cloudflared/tunnel.env and credentials.json, then re-run."
  echo "cloudflared: docs/cloudflare-tunnel.md"
  exit 0
fi
if ! uuid_ok "${tunnel_id}"; then
  echo "TUNNEL_ID is not a UUID" >&2
  exit 1
fi

cat > "${CONFIG}.tmp" <<EOF
# Generated by scripts/render-cloudflared.sh. Do not edit.
# Outbound-only connector. No inbound ports. Unknown hostnames get 404.
# warp-routing is off so this tunnel is not a path into the LAN.
tunnel: ${tunnel_id}
credentials-file: /etc/cloudflared/credentials.json
# QUIC between cloudflared and the edge drops gRPC trailers. HTTP/2 does not.
protocol: http2
warp-routing:
  enabled: false
ingress:
${rules}  - service: http_status:404
EOF
mv "${CONFIG}.tmp" "${CONFIG}"
chmod 644 "${CONFIG}"
echo "cloudflared: wrote ${CONFIG}"
