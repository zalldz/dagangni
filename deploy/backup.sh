#!/usr/bin/env bash
# Backup harian PostgreSQL Dagangni → backup/dagangni-YYYYMMDD.sql.gz, simpan 14 hari. Dijalankan cron.
set -euo pipefail
cd "$(dirname "$0")/.."
f="backup/dagangni-$(date +%Y%m%d).sql.gz"
docker exec dagangni-db pg_dump -U dagangni --no-owner dagangni | gzip -9 > "$f.tmp"
[ -s "$f.tmp" ] && mv "$f.tmp" "$f" && chmod 600 "$f"   # file kosong (dump gagal) tidak menimpa backup yang baik
find backup -name 'dagangni-*.sql.gz' -mtime +14 -delete
# pulihkan: gunzip -c backup/dagangni-YYYYMMDD.sql.gz | docker exec -i dagangni-db psql -U dagangni -d <db-kosong>
