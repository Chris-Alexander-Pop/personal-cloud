# Cloudflare Tunnel

`route.exposure: cloudflare` publishes one hostname through an outbound `cloudflared` connector. The hostname is a proxied CNAME on your Cloudflare zone. The VM opens no port for that app, and the app is not added to the public Caddy listener.

Other exposures are unchanged. `public` still expects an A/AAAA record at the VM and uses Caddy on 80/443. `private` stays on Tailscale. An app joins the tunnel only when its manifest says so.

## What this protects

Cloudflare's edge answers the public name. A flood aimed at that name hits Cloudflare, not the house. The connector dials out to Cloudflare (`TCP 7844`). There is no inbound forward, so a scan of the home IP does not find the service.

The generated tunnel config is an allowlist:

- one hostname per opted-in app
- catch-all `404`
- `warp-routing` off, so the tunnel is not a route into the LAN
- no published Docker ports, and host-network compose templates are rejected

`cloudflared` runs as uid 65532, read-only, with every capability dropped. The tunnel credential stays in `platform/cloudflared/credentials.json` on the VM (mode 600). It is not committed. The zone login file `cert.pem` should not be left on the VM.

## What this does not do

A tunnel hides the origin of the names that use it. It does not hide the home IP if some other record still points at it. Every `exposure: public` app with an A/AAAA record publishes that IP, and ports 80/443 stay open for those apps. A volumetric flood aimed at the IP can still fill the uplink.

Cloudflare sees client IPs, hostnames, sizes, timing, and HTTP paths, including gRPC method paths. Payloads are whatever the app sends. Do not put Cloudflare Access in front of a client that cannot complete a browser login. Do not enable WARP private routing on this tunnel.

## Opt in

```yaml
route:
  exposure: cloudflare
  host: notes.example.com
  origin: http          # HTTP/1.1 to the container
```

`origin: http2` is for a gRPC server. `cloudflared` cannot speak HTTP/2 to a cleartext origin, and the QUIC tunnel transport drops gRPC trailers. For `http2` the ship pipeline writes a private Caddy site (`tunnel-origin`, docker network only, port 8443, internal certificate) that speaks h2c to the container. `cloudflared` uses the HTTP/2 edge transport and checks that internal CA.

Allowed compose templates are the ones that do not bind the VM: `default`, `with-postgres`, `with-db`, `with-media-volume`, `with-data-volume`. `with-postgres` and `with-db` keep the database on the app's internal network and do not publish a host port, so a tunnel in front of the app does not expose the database.

```bash
pc ship --cloudflare --wait
```

Ship removes the app's public Caddy site, writes `platform/cloudflared/ingress/<app>.fragment`, rebuilds `config.yml`, and restarts the connector if it is already running. Switching the app back to `private` or `public` deletes that fragment on the next ship.

## One-time setup

The zone has to be on Cloudflare (the nameservers, not just the registrar). Create a locally-managed tunnel. Do not paste a dashboard run-token into compose. A token-managed tunnel stores routes in Cloudflare and will fight the file this repo generates.

Names below are placeholders. Your tunnel name and id go in `platform/cloudflared/tunnel.env` on the VM. That file is gitignored. Copy [tunnel.env.example](../platform/cloudflared/tunnel.env.example).

On a machine with a browser:

```bash
cloudflared tunnel login
cloudflared tunnel create example-tunnel
cloudflared tunnel route dns example-tunnel api.dev-server.example.com
```

`tunnel route dns` creates a proxied CNAME to `<uuid>.cfargotunnel.com`. Do not add an A or AAAA for that name. Do not run it for the name clients use (`api.example.com`). That name is a proxied CNAME to `api.dev-server.example.com`. Retarget only that CNAME when the app moves to another host. `tunnel route dns` on `api.example.com` would replace the alias and pin the app name to this tunnel.

After the CNAME exists, delete `cert.pem` from the login machine. That file can edit zone DNS. The tunnel JSON cannot.

On the VM:

```bash
sudo install -m 600 -o 65532 -g 65532 /path/to/<uuid>.json \
  /opt/personal-cloud/platform/cloudflared/credentials.json
printf 'TUNNEL_ID=<uuid>\nTUNNEL_NAME=example-tunnel\n' | \
  sudo tee /opt/personal-cloud/platform/cloudflared/tunnel.env
sudo bash /opt/personal-cloud/scripts/setup-cloudflared.sh
```

`cloudflared` is pinned in platform compose and only starts with compose profile `tunnel`. `docker compose up -d` without the profile leaves it stopped.

Repeat `tunnel route dns` for each new `<service>.dev-server.example.com` name before the first ship of that app, then add a proxied alias at the stable name. The connector does not create DNS by itself, because the VM does not hold a zone credential.

Run one connector per tunnel id. A second connector on the same id splits requests across origins.

## Edge settings for an API hostname

In the Cloudflare dashboard for your zone:

| Setting | Value |
|---|---|
| DNS for the tunnel name | Proxied CNAME only |
| SSL/TLS | Full |
| Always Use HTTPS | On |
| Minimum TLS | 1.2 |
| Network → gRPC | On if a tunneled app speaks gRPC |
| Bot Fight / Browser Integrity Check | Skip on API hostnames. Challenges break non-browser clients |
| WAF managed rules | On |
| Rate limiting | Block bursts per IP on that hostname if the plan includes it |
| I'm Under Attack | Off by default. It serves a challenge page |
| Access application | None on hostnames whose clients cannot complete a browser login |
| Spectrum | Not used |

Grey-cloud (DNS only) bypasses Cloudflare and will not connect to a tunnel CNAME.

## HTTP/2 origin

A gRPC server on one container port uses `origin: http2`:

```yaml
name: relay
service:
  container: relay
  port: 8443
route:
  exposure: cloudflare
  host: api.example.com
  origin: http2
compose:
  template: with-data-volume
```

Bind the server to `0.0.0.0` inside the container network namespace. The compose template does not publish that port on the host. Clients use `https://api.example.com` on port 443.

Cloudflare can close a quiet gRPC stream after a stretch with no bytes. The connector config forces the HTTP/2 edge transport because the QUIC transport drops gRPC trailers. `server closed the stream without sending trailers` means the edge did not pass them.

## Firewall

Tunneled apps need no inbound rule. Outbound TCP 7844 and 443 are enough for the connector.

Keep 80/443 open only while some app is still `exposure: public`. When nothing is, removing those allows does not affect the tunnel, and it removes the public listener a direct-to-IP flood would hit. SSH can stay on Tailscale only.

This script does not change `ufw`.
