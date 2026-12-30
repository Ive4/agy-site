#!/usr/bin/env bash
set -euo pipefail

VERSION="${1:-1.0.0}"
VERSION="${VERSION#v}"
DIST_DIR="${DIST_DIR:-dist}"
TEMPLATE_DIR="${TEMPLATE_DIR:-plugins/devsite}"
OUTPUT_DIR="${OUTPUT_DIR:-dist/agy-plugins}"

mkdir -p "$OUTPUT_DIR"

TARGETS=(
  "windows:amd64:devsite.exe:zip"
  "darwin:arm64:devsite:tar.gz"
  "darwin:amd64:devsite:tar.gz"
  "linux:amd64:devsite:tar.gz"
  "linux:arm64:devsite:tar.gz"
)

# Validate plugin.json top-level key whitelist via jq if available.
if command -v jq >/dev/null 2>&1; then
  BAD_KEYS="$(jq -r 'keys - ["name","displayName","version","description","logo","author","homepage","repository","suggestedPrompts","disabled"] | .[]' "$TEMPLATE_DIR/plugin.json")"
  if [ -n "$BAD_KEYS" ]; then
    echo "ERROR: plugin.json contains non-whitelisted keys: $BAD_KEYS" >&2
    exit 1
  fi
fi

CHECKSUM_FILE="$OUTPUT_DIR/checksums-plugins.txt"
: > "$CHECKSUM_FILE"

for entry in "${TARGETS[@]}"; do
  IFS=':' read -r GOOS GOARCH BIN_NAME EXT <<< "$entry"

  BIN_SRC=""
  for candidate in \
    "$DIST_DIR/devsite_${GOOS}_${GOARCH}_v1/$BIN_NAME" \
    "$DIST_DIR/devsite_${GOOS}_${GOARCH}/$BIN_NAME"; do
    if [ -f "$candidate" ]; then
      BIN_SRC="$candidate"
      break
    fi
  done

  if [ -z "$BIN_SRC" ]; then
    echo "Skipping ${GOOS}/${GOARCH}: binary not found under $DIST_DIR" >&2
    continue
  fi

  STAGE="$OUTPUT_DIR/stage_${GOOS}_${GOARCH}"
  rm -rf "$STAGE"
  mkdir -p "$STAGE/bin" "$STAGE/assets" "$STAGE/rules" "$STAGE/skills/devsite-publish"

  cp "$BIN_SRC" "$STAGE/bin/$BIN_NAME"
  if [ "$GOOS" != "windows" ]; then
    chmod 0755 "$STAGE/bin/$BIN_NAME"
  fi
  cp "$TEMPLATE_DIR/assets/logo.svg" "$STAGE/assets/logo.svg"
  cp "$TEMPLATE_DIR/rules/AGENTS.md" "$STAGE/rules/AGENTS.md"
  cp "$TEMPLATE_DIR/skills/devsite-publish/SKILL.md" "$STAGE/skills/devsite-publish/SKILL.md"

  if command -v jq >/dev/null 2>&1; then
    jq --arg v "$VERSION" '.version = $v' "$TEMPLATE_DIR/plugin.json" > "$STAGE/plugin.json"
  else
    cp "$TEMPLATE_DIR/plugin.json" "$STAGE/plugin.json"
  fi

  if [ "$GOOS" = "windows" ]; then
    MCP_CMD='./bin/devsite.exe'
    HOOK_SESSION='.\\bin\\devsite.exe hook session-start'
    HOOK_GUARD='.\\bin\\devsite.exe hook pre-publish-guard'
  else
    MCP_CMD='./bin/devsite'
    HOOK_SESSION='./bin/devsite hook session-start'
    HOOK_GUARD='./bin/devsite hook pre-publish-guard'
  fi

  cat > "$STAGE/mcp_config.json" <<EOF
{
  "mcpServers": {
    "devsite": {
      "command": "${MCP_CMD}",
      "args": [
        "mcp",
        "--data-dir",
        "\${PLUGIN_DATA}"
      ],
      "cwd": "\${PLUGIN_ROOT}",
      "env": {
        "DEVSITE_LOG_LEVEL": "info"
      }
    }
  }
}
EOF

  cat > "$STAGE/hooks.json" <<EOF
{
  "devsite-context": {
    "enabled": true,
    "SessionStart": [
      {
        "type": "command",
        "command": "${HOOK_SESSION}",
        "timeout": 5
      }
    ]
  },
  "devsite-publish-guard": {
    "enabled": true,
    "PreToolUse": [
      {
        "matcher": ".*devsite_publish.*|.*devsite_delete.*|run_command",
        "hooks": [
          {
            "type": "command",
            "command": "${HOOK_GUARD}",
            "timeout": 10
          }
        ]
      }
    ]
  }
}
EOF

  ARCHIVE_NAME="devsite-agy-plugin_${VERSION}_${GOOS}_${GOARCH}.${EXT}"
  ARCHIVE_PATH="$OUTPUT_DIR/$ARCHIVE_NAME"
  rm -f "$ARCHIVE_PATH"

  if [ "$EXT" = "zip" ]; then
    (cd "$STAGE" && zip -qr "$(cd - >/dev/null && pwd)/$ARCHIVE_PATH" .)
  else
    tar -czf "$ARCHIVE_PATH" -C "$STAGE" .
  fi

  if command -v sha256sum >/dev/null 2>&1; then
    (cd "$OUTPUT_DIR" && sha256sum "$ARCHIVE_NAME") >> "$CHECKSUM_FILE"
  elif command -v shasum >/dev/null 2>&1; then
    (cd "$OUTPUT_DIR" && shasum -a 256 "$ARCHIVE_NAME") >> "$CHECKSUM_FILE"
  fi

  rm -rf "$STAGE"
  echo "Packaged $ARCHIVE_PATH"
done
