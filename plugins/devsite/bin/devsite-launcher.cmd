: << 'BATCH_END'
@echo off
if exist "%~dp0windows-amd64\devsite.exe" (
  "%~dp0windows-amd64\devsite.exe" %*
  exit /b %ERRORLEVEL%
)
"%~dp0devsite.exe" %*
exit /b %ERRORLEVEL%
BATCH_END
#!/bin/sh
set -eu
DIR="$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)"
OS="$(uname -s | tr '[:upper:]' '[:lower:]')"
ARCH="$(uname -m)"
case "$ARCH" in
  x86_64|amd64) ARCH="amd64" ;;
  arm64|aarch64) ARCH="arm64" ;;
  *) echo "unsupported arch: $ARCH" >&2; exit 1 ;;
esac
if [ -x "$DIR/${OS}-${ARCH}/devsite" ]; then
  exec "$DIR/${OS}-${ARCH}/devsite" "$@"
fi
exec "$DIR/devsite" "$@"
