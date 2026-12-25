# Private HTTPS

Forgejo and the git webhook receiver stay off the public internet.

The VM's public address does not accept inbound 443 from the internet. Publishing a port on `0.0.0.0` would not make GitHub able to connect, and it would put a home service on the WAN if the router later forwards the port. Do not do that.

## Names

Private apps use `https://<name>.example.ts.net`. Caddy on the VM serves those names with `tls internal`. The browser has to trust Caddy's local CA.

`platform/tailnet-dns` answers those names with the VM Tailscale address from `TAILNET_BIND` (`100.x.x.x`). It listens only on that address, port 53. Tailscale split DNS for `example.ts.net` has to point at `100.x.x.x` so every tailnet device can resolve the names. Until that split DNS route exists, a client can use `/etc/hosts` entries for the same names.

Old IP:port URLs stay up.

Copy `platform/caddy/tailnet-services.caddy.example` to the gitignored `platform/caddy/tailnet-services.caddy` on the VM and fill in your names. The live site list stays on the machine.

## Forgejo

Browse `https://private-git.example.ts.net` or `https://forgejo.example.ts.net`.

`platform/private-edge` still publishes the older Tailscale listener:

| Host | Container | What it reaches |
| --- | --- | --- |
| `100.x.x.x:8444` | `forgejo-https:8444` | `private-git:3000` on `personal-cloud_edge` |

That certificate is signed by a local CA. The private key stays in `platform/private-edge/certs/` on the VM, mode 600, and is not committed. SSH on `100.x.x.x:2222` is unchanged. Plain HTTP on `100.x.x.x:8050` stays for existing clones.

```bash
cd /opt/personal-cloud/platform/private-edge
cp .env.example .env   # set TAILNET_BIND, chmod 600
docker compose up -d
```

## GitHub webhooks

The webhook receiver accepts repository events only on `POST /webhooks/git/*`. The hooks container forwards that path to the API and answers 404 for everything else. It is published on `127.0.0.1:18080` and has no WAN binding.

GitHub cannot reach a localhost port. A public front door has to terminate a publicly trusted certificate and forward only that path. Tailscale Funnel does that without opening the house:

```bash
bash /opt/personal-cloud/scripts/expose-git-webhook.sh
```

Funnel serves `https://<machine>.<tailnet>.ts.net:10000/webhooks/git/<id>` and nothing else on that name. Set `GIT_WEBHOOK_BASE_URL` to `https://<machine>.<tailnet>.ts.net:10000`. Funnel stays off port 443 so the private Caddy names can use normal HTTPS. The rest of the app UI stays on the private tailnet names, with `https://100.x.x.x:8443` still available. The public Funnel name is IPv6-only.
