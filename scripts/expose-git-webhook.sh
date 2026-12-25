#!/usr/bin/env bash
# Publish only the git webhook path on the public internet.
# Tailscale Funnel terminates a public certificate. The house IP is not published
# and no WAN port is opened. Every other path stays off the internet.
# Funnel uses 10000 so Tailscale 443 can reach Caddy names.
set -euo pipefail

code="$(curl -sS -o /dev/null -w '%{http_code}' --max-time 3 -X POST http://127.0.0.1:18080/webhooks/git/0 || true)"
if [[ -z "${code}" || "${code}" == "000" ]]; then
  echo "git webhook receiver is not answering on 127.0.0.1:18080" >&2
  exit 1
fi

# Drop the old 443 Funnel if it is still there. 443 is for private Caddy names.
tailscale funnel --https=443 off >/dev/null 2>&1 || true

# Returns quickly once Funnel is enabled. If the tailnet has it off, Tailscale
# prints an admin URL and waits; the timeout stops that wait.
if ! timeout 20 tailscale funnel --bg --yes --https=10000 --set-path=/webhooks/git http://127.0.0.1:18080; then
  echo "Funnel is not enabled on this tailnet. Open the admin URL Tailscale printed, then run this script again." >&2
  exit 1
fi
echo
tailscale funnel status
echo
echo "Set GIT_WEBHOOK_BASE_URL to https://<machine>.<tailnet>.ts.net:10000"
