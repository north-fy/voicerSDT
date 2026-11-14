#!/usr/bin/env bash
# Runs Voicer with local secrets from .env.local (gitignored).
#
#   ./scripts/run.sh            # packaged app from bin/voicer.app
#   ./scripts/run.sh dev        # wails3 dev with hot reload
#   ./scripts/run.sh -- <cmd>   # any other command with the env loaded
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
ENV_FILE="$ROOT/.env.local"
APP="$ROOT/bin/voicer.app/Contents/MacOS/voicer"

if [ -f "$ENV_FILE" ]; then
  set -a
  # shellcheck disable=SC1090
  . "$ENV_FILE"
  set +a
fi

if [ -z "${DEEPGRAM_API_KEY:-}" ]; then
  echo "warning: DEEPGRAM_API_KEY is empty; transcription will be disabled" >&2
fi

mode="${1:-app}"
case "$mode" in
  app)
    shift || true
    if [ ! -x "$APP" ]; then
      echo "voicer.app is not built: run 'wails3 package' first" >&2
      exit 1
    fi
    exec "$APP" "$@"
    ;;
  dev)
    shift || true
    exec wails3 dev -config "$ROOT/build/config.yml" "$@"
    ;;
  --)
    shift
    exec "$@"
    ;;
  *)
    exec "$@"
    ;;
esac
