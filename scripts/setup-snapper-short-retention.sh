#!/usr/bin/env bash
# Short Btrfs snapper retention (3–5 days). Run with sudo on the laptop.
set -euo pipefail

pacman -S --needed --noconfirm snapper

if [[ ! -f /etc/snapper/configs/root ]]; then
  snapper -c root create-config /
fi

# Keep timeline snapshots brief — restic owns longer retention off-box.
for key in TIMELINE_LIMIT_HOURLY TIMELINE_LIMIT_DAILY TIMELINE_LIMIT_WEEKLY TIMELINE_LIMIT_MONTHLY TIMELINE_LIMIT_YEARLY; do
  :
done
snapper -c root set-config "TIMELINE_CREATE=yes"
snapper -c root set-config "TIMELINE_CLEANUP=yes"
snapper -c root set-config "TIMELINE_LIMIT_HOURLY=0"
snapper -c root set-config "TIMELINE_LIMIT_DAILY=5"
snapper -c root set-config "TIMELINE_LIMIT_WEEKLY=0"
snapper -c root set-config "TIMELINE_LIMIT_MONTHLY=0"
snapper -c root set-config "TIMELINE_LIMIT_YEARLY=0"
snapper -c root set-config "NUMBER_LIMIT=10"
snapper -c root set-config "NUMBER_LIMIT_IMPORTANT=5"

systemctl enable --now snapper-timeline.timer snapper-cleanup.timer
echo "snapper root config: daily timeline, keep 5 days"
snapper -c root get-config | head -40
