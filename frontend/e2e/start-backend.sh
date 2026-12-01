#!/usr/bin/env bash
# Starts the real Go backend for the "integration" Playwright project:
# builds it, serves the already-built frontend/dist, uses a throwaway DB and storage.
set -euo pipefail
PORT="${1:-3997}"
HERE="$(cd "$(dirname "$0")" && pwd)"
ROOT="$HERE/../.."
WORK="$(mktemp -d)"
# not `exec`: the shell must outlive the server so this cleanup runs when Playwright stops it
# (playwright.config.ts sends SIGTERM via gracefulShutdown; its default SIGKILL would skip this)
PID=""
trap '[ -n "$PID" ] && kill "$PID" 2>/dev/null; rm -rf "$WORK"' EXIT
trap 'exit 143' INT TERM

(cd "$ROOT/backend" && go build -o "$WORK/simp" ./cmd/main.go)
mkdir -p "$WORK/frontend"
cp -r "$ROOT/frontend/dist" "$WORK/frontend/dist"
cp -r "$ROOT/backend/frontend/static" "$WORK/frontend/static"

sed -e "s/port: 3000/port: $PORT/" \
    -e "s/localhost:3000/localhost:$PORT/g" \
    -e 's/your-secret-key-here/e2e-jwt-secret-0123456789abcdef0123/' \
    -e 's/your-upload-key/e2e-upload-key/' \
    -e 's/youremail@example.com/e2e@example.com/' \
    -e 's/password: "password"/password: "e2e-password"/' \
    "$ROOT/backend/config.yaml" > "$WORK/config.yaml"
# Quiet console: debug logging would flood the Playwright output
sed -i 's/console_output: true/console_output: false/' "$WORK/config.yaml"
# Login is always rate limited (5/min); allow more so --repeat-each runs don't trip it
sed -i 's/requests: 5$/requests: 100/' "$WORK/config.yaml"

cd "$WORK"
./simp &
PID=$!
wait "$PID"
