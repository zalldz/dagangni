#!/usr/bin/env bash
# Menjalankan Dagangni (dipakai PM2). Rahasia dibaca dari ../.env, tidak pernah ditulis di sini.
set -euo pipefail
cd "$(dirname "$0")/.."
set -a; source .env; set +a
export DATABASE_URL="postgres://dagangni:${DB_PASSWORD}@127.0.0.1:5433/dagangni"
export HOST="${HOST:-127.0.0.1}" PORT="${PORT:-8099}" COOKIE_SECURE="${COOKIE_SECURE:-1}"
exec backend/dagangni
