#!/usr/bin/env bash
set -euo pipefail

APP_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
PID_FILE="${DEVSITE_PID_FILE:-$APP_DIR/run/devsite.pid}"
FORCE=0

if [[ "${1:-}" == "--force" || "${1:-}" == "-f" ]]; then
  FORCE=1
fi

is_devsite_pid() {
  local pid="$1"
  [[ -n "$pid" && "$pid" =~ ^[0-9]+$ ]] || return 1
  kill -0 "$pid" 2>/dev/null || return 1
  if [[ -r "/proc/$pid/cmdline" ]]; then
    tr '\0' ' ' < "/proc/$pid/cmdline" | grep -q "devsite"
    return $?
  fi
  ps -p "$pid" -o comm= 2>/dev/null | grep -q "devsite"
}

if [[ ! -f "$PID_FILE" ]]; then
  echo "DevSite is not running (PID file not found: $PID_FILE)."
  exit 0
fi

PID="$(tr -d '[:space:]' < "$PID_FILE" || true)"
if [[ -z "$PID" || ! "$PID" =~ ^[0-9]+$ ]]; then
  echo "Removing invalid PID file: $PID_FILE"
  rm -f "$PID_FILE"
  exit 0
fi

if ! kill -0 "$PID" 2>/dev/null; then
  echo "DevSite is not running (stale PID: $PID). Cleaning PID file."
  rm -f "$PID_FILE"
  exit 0
fi

if ! is_devsite_pid "$PID"; then
  echo "ERROR: PID $PID does not look like a devsite process; refusing to signal it." >&2
  exit 1
fi

echo "Stopping DevSite (PID: $PID)..."
if [[ "$FORCE" -eq 1 ]]; then
  kill -KILL "$PID" 2>/dev/null || true
else
  kill -TERM "$PID" 2>/dev/null || true
fi

# Wait up to 10s for graceful shutdown and SQLite WAL checkpoint.
for _ in $(seq 1 50); do
  if ! kill -0 "$PID" 2>/dev/null; then
    rm -f "$PID_FILE"
    echo "DevSite stopped cleanly."
    exit 0
  fi
  sleep 0.2
done

echo "WARNING: DevSite (PID: $PID) did not exit within 10s; sending SIGKILL..." >&2
kill -KILL "$PID" 2>/dev/null || true
for _ in $(seq 1 10); do
  if ! kill -0 "$PID" 2>/dev/null; then
    rm -f "$PID_FILE"
    echo "DevSite stopped (forced)."
    exit 0
  fi
  sleep 0.2
done

echo "ERROR: Failed to stop DevSite (PID: $PID)." >&2
exit 1
