# Shared storage MinIO

Tailscale-only S3, separate from a per-app `with-minio` template.

| | |
|--|--|
| API (Tailscale) | `http://100.x.x.x:9100` from `STORAGE_BIND` |
| API (LAN) | `http://192.168.x.x:9100` from `STORAGE_BIND_LAN`, optional |
| Console | `:9101` on the same binds |
| Data | `/opt/personal-cloud/data/storage/minio` |

Copy [apps/storage/.env.example](../apps/storage/.env.example) to `apps/storage/.env` on the VM (chmod 600). The script fills a root password on first run if the example still says `change-me`.

## Buckets

The bucket list is not in git. Copy [apps/storage/buckets.example](../apps/storage/buckets.example) to `apps/storage/buckets.conf` on the VM and on any laptop that runs the account script. `buckets.conf` is gitignored.

Each line is `id`, `quota`, `anonymous`, and an optional MinIO bucket name. The script creates that bucket, a policy limited to it, and a user `svc-<id>`. Keys are written to `apps/storage/clients.env` (chmod 600, gitignored). A later run keeps existing secrets. `CREATE_KEYS=1` rotates every user.

`quota` is a MinIO size (`400GiB`) or `-`. `anonymous` is `none` or `-`.

## Deploy (on VM)

```bash
cd /opt/personal-cloud
./scripts/deploy-storage.sh
CREATE_KEYS=1 ./scripts/storage-service-accounts.sh   # once, or to rotate
```

`deploy-storage.sh` reuses a local `minio/minio` and `minio/mc` image when the registry pull fails.

## Laptop

Copy the keys you use from the VM's `clients.env` to `~/.config/pc/storage-clients.env`. Do not commit that file. rclone mounts, restic, and BuildKit cache settings stay on the machine that uses them.

BuildKit can point `--cache-to type=s3` at one of these buckets. `scripts/install-laptop-docker.sh` wires a local `docker-build-s3cache` wrapper that sources `~/.config/pc/buildkit-minio.env`.

## Hygiene

- Do not bind `:9100` or `:9101` on `0.0.0.0`. Use `STORAGE_BIND` (Tailscale) and optional `STORAGE_BIND_LAN`.
- The LAN listener is plain HTTP. Keep it off the public internet.
- Buckets marked `anonymous none` reject unauthenticated reads. Client-side encryption (rclone crypt, restic) is separate and stays out of this repo.
