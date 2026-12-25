#!/usr/bin/env bash
# Safe weekly prune on deploy (no volume deletes). Install via crontab -e as deploy:
#   15 4 * * 0 /opt/personal-cloud/scripts/weekly-docker-prune.sh >>/opt/personal-cloud/data/storage/prune.log 2>&1
set -euo pipefail
docker builder prune -af --reserved-space 20GB
docker image prune -f
docker system df
