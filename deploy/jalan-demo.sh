#!/usr/bin/env bash
# Menjalankan instance DEMO Dagangni (DB terpisah, tanpa Telegram). Rahasia di ~/.secrets/dagangni-demo.env.
set -euo pipefail
cd "$(dirname "$0")/.."
set -a; . ~/.secrets/dagangni-demo.env; set +a
export HOST="127.0.0.1" PORT="8099" COOKIE_SECURE="1"
exec backend/dagangni
