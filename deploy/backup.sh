#!/usr/bin/env bash
# Backup harian database ARVE Leadgen ke luar server. Jalankan lewat cron user leadgen.
# Butuh: pg_dump, DATABASE_URL, dan tujuan salinan (mis. rclone remote) di BACKUP_REMOTE.
set -euo pipefail
source /etc/arve-leadgen/env
out="/var/backups/arve-leadgen/leadgen-$(date +%Y%m%d-%H%M).sql.gz"
mkdir -p "$(dirname "$out")"
pg_dump --no-owner --no-privileges "$DATABASE_URL" | gzip > "$out"
find /var/backups/arve-leadgen -name 'leadgen-*.sql.gz' -mtime +14 -delete
if [ -n "${BACKUP_REMOTE:-}" ]; then rclone copy "$out" "$BACKUP_REMOTE"; fi
echo "backup: $out"
