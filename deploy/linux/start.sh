#!/usr/bin/env bash
set -euo pipefail

APP_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
ENV_FILE="${DEVSITE_ENV_FILE:-$APP_DIR/devsite.env}"

if [[ -f "$ENV_FILE" ]]; then
  set -a
  # shellcheck disable=SC1090
  source "$ENV_FILE"
  set +a
fi

BIN_PATH="$APP_DIR/devsite"
DEVSITE_LISTEN="${DEVSITE_LISTEN:-0.0.0.0:8080}"
DEVSITE_PUBLIC_URL="${DEVSITE_PUBLIC_URL:-http://127.0.0.1:8080}"
DEVSITE_DATA_DIR="${DEVSITE_DATA_DIR:-$APP_DIR/data}"
DEVSITE_LOG_LEVEL="${DEVSITE_LOG_LEVEL:-info}"
DEVSITE_ALLOW_INSECURE_COOKIE="${DEVSITE_ALLOW_INSECURE_COOKIE:-true}"
DEVSITE_ALLOW_FRAME_EMBED="${DEVSITE_ALLOW_FRAME_EMBED:-false}"

RUN_DIR="$APP_DIR/run"
LOG_DIR="$APP_DIR/logs"
PID_FILE="${DEVSITE_PID_FILE:-$RUN_DIR/devsite.pid}"
LOG_FILE="${DEVSITE_LOG_FILE:-$LOG_DIR/devsite.log}"
SECRET_FILE="$DEVSITE_DATA_DIR/.session_secret"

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

if [[ ! -x "$BIN_PATH" ]]; then
  echo "ERROR: executable not found or not executable: $BIN_PATH" >&2
  exit 1
fi

mkdir -p "$DEVSITE_DATA_DIR" "$RUN_DIR" "$LOG_DIR"

if [[ -f "$PID_FILE" ]]; then
  OLD_PID="$(tr -d '[:space:]' < "$PID_FILE" || true)"
  if is_devsite_pid "$OLD_PID"; then
    echo "DevSite is already running (PID: $OLD_PID)."
    echo "  URL: $DEVSITE_PUBLIC_URL/admin/"
    echo "  Log: $LOG_FILE"
    exit 0
  else
    rm -f "$PID_FILE"
  fi
fi

# Persist a random session secret across restarts so admin sessions remain valid.
if [[ -z "${DEVSITE_SESSION_SECRET:-}" ]]; then
  if [[ -f "$SECRET_FILE" ]]; then
    DEVSITE_SESSION_SECRET="$(tr -d '[:space:]' < "$SECRET_FILE")"
  else
    if command -v openssl >/dev/null 2>&1; then
      DEVSITE_SESSION_SECRET="$(openssl rand -hex 32)"
    else
      DEVSITE_SESSION_SECRET="$(od -An -N32 -tx1 /dev/urandom | tr -d ' \n')"
    fi
    (
      umask 077
      printf '%s\n' "$DEVSITE_SESSION_SECRET" > "$SECRET_FILE"
    )
    chmod 600 "$SECRET_FILE" 2>/dev/null || true
  fi
fi

export DEVSITE_LISTEN DEVSITE_PUBLIC_URL DEVSITE_DATA_DIR DEVSITE_LOG_LEVEL DEVSITE_SESSION_SECRET

ARGS=(
  serve
  --listen "$DEVSITE_LISTEN"
  --public-url "$DEVSITE_PUBLIC_URL"
  --data-dir "$DEVSITE_DATA_DIR"
  --log-level "$DEVSITE_LOG_LEVEL"
)

if [[ -n "${DEVSITE_PREVIEW_DOMAIN:-}" ]]; then
  ARGS+=(--preview-domain "$DEVSITE_PREVIEW_DOMAIN")
fi
if [[ -n "${DEVSITE_ADMIN_PASSWORD:-}" ]]; then
  ARGS+=(--admin-password "$DEVSITE_ADMIN_PASSWORD")
fi
if [[ "${DEVSITE_ALLOW_INSECURE_COOKIE,,}" == "true" || "$DEVSITE_ALLOW_INSECURE_COOKIE" == "1" ]]; then
  ARGS+=(--allow-insecure-cookie)
fi
if [[ "${DEVSITE_ALLOW_FRAME_EMBED,,}" == "true" || "$DEVSITE_ALLOW_FRAME_EMBED" == "1" ]]; then
  ARGS+=(--allow-frame-embed)
fi
if [[ -n "${DEVSITE_TUNNEL:-}" ]]; then
  ARGS+=(--tunnel "$DEVSITE_TUNNEL")
fi

LOG_START_LINES=0
if [[ -f "$LOG_FILE" ]]; then
  LOG_START_LINES="$(wc -l < "$LOG_FILE" | tr -d '[:space:]')"
fi

nohup "$BIN_PATH" "${ARGS[@]}" >> "$LOG_FILE" 2>&1 < /dev/null &
NEW_PID=$!
echo "$NEW_PID" > "$PID_FILE"

# Wait up to 5s for process startup and healthz probe.
PORT="${DEVSITE_LISTEN##*:}"
HEALTH_URL="http://127.0.0.1:${PORT}/api/v1/healthz"
HEALTHY=0

for _ in $(seq 1 25); do
  if ! kill -0 "$NEW_PID" 2>/dev/null; then
    rm -f "$PID_FILE"
    echo "ERROR: DevSite exited immediately during startup. Recent log output:" >&2
    tail -n 30 "$LOG_FILE" >&2 || true
    exit 1
  fi
  if command -v curl >/dev/null 2>&1; then
    if curl -fsS --max-time 1 "$HEALTH_URL" >/dev/null 2>&1; then
      HEALTHY=1
      break
    fi
  elif command -v wget >/dev/null 2>&1; then
    if wget -q -T 1 -O /dev/null "$HEALTH_URL" >/dev/null 2>&1; then
      HEALTHY=1
      break
    fi
  else
    sleep 0.5
    HEALTHY=1
    break
  fi
  sleep 0.2
done

echo "DevSite started (PID: $NEW_PID)"
echo "  Listen: $DEVSITE_LISTEN"
echo "  Public: $DEVSITE_PUBLIC_URL/admin/"
echo "  Data:   $DEVSITE_DATA_DIR"
echo "  Log:    $LOG_FILE"

if [[ "$HEALTHY" -eq 0 ]]; then
  echo "WARNING: healthz probe ($HEALTH_URL) did not respond within 5s; check $LOG_FILE." >&2
fi

if [[ -z "${DEVSITE_ADMIN_PASSWORD:-}" ]]; then
  GEN_LINE="$(tail -n +"$((LOG_START_LINES + 1))" "$LOG_FILE" | grep -m1 "Generated initial admin password" || true)"
  if [[ -n "$GEN_LINE" ]]; then
    echo "  $GEN_LINE"
  fi
fi
