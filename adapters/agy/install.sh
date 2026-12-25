#!/usr/bin/env bash
set -euo pipefail

START_TS=$(date '+%F %T')
START_EPOCH=$(date +%s)
echo "START=$START_TS"
trap 'rc=$?; END_TS=$(date "+%F %T"); END_EPOCH=$(date +%s); echo "END=$END_TS ELAPSED=$((END_EPOCH-START_EPOCH))s EXIT=$rc"; exit $rc' EXIT

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
OPENCODE_ROOT="$(cd "$SCRIPT_DIR/../.." && pwd)"
GEMINI_CONFIG="${GEMINI_CONFIG_DIR:-$HOME/.gemini/config}"

link_item() {
  local target="$1"
  local link_path="$2"
  mkdir -p "$(dirname "$link_path")"
  if [ -L "$link_path" ]; then
    local cur
    cur="$(readlink "$link_path")"
    if [ "$cur" = "$target" ]; then
      echo "OK (unchanged): $link_path -> $target"
      return 0
    fi
    ln -sfn "$target" "$link_path"
    echo "UPDATED: $link_path -> $target (was $cur)"
    return 0
  fi
  if [ -e "$link_path" ]; then
    local backup="/tmp/opencode/agy-backup-$(date +%Y%m%d-%H%M%S)-$(basename "$link_path")"
    mkdir -p /tmp/opencode
    mv "$link_path" "$backup"
    echo "BACKED UP existing path to $backup"
  fi
  ln -s "$target" "$link_path"
  echo "LINKED: $link_path -> $target"
}

# 1. Internal single-source symlinks for global & workspace AGENTS.md inside plugin/rules/
#    Note: In agy plugin rules/, AGENTS.md and GEMINI.md are always_on without YAML frontmatter.
link_item "../../../../AGENTS.md" "$SCRIPT_DIR/plugin/rules/AGENTS.md"
link_item "../../../../workspaces/AGENTS.md" "$SCRIPT_DIR/plugin/rules/GEMINI.md"

# 2. Ensure hook & session scripts are executable
chmod +x \
  "$SCRIPT_DIR/plugin/hooks/safety_guard.py" \
  "$SCRIPT_DIR/plugin/hooks/memory_guard.py" \
  "$SCRIPT_DIR/plugin/hooks/ctx_guard.py" \
  "$SCRIPT_DIR/plugin/hooks/test_hooks.py" \
  "$SCRIPT_DIR/plugin/skills/session/scripts/agy_session.py"

# 3. Map into ~/.gemini/config/
link_item "$SCRIPT_DIR/skills.json" "$GEMINI_CONFIG/skills.json"
link_item "$SCRIPT_DIR/plugin" "$GEMINI_CONFIG/plugins/opencode-compat"

# 4. Health checks
echo "--- Health Checks ---"
for f in \
  "$OPENCODE_ROOT/AGENTS.md" \
  "$OPENCODE_ROOT/workspaces/AGENTS.md" \
  "$SCRIPT_DIR/plugin/rules/AGENTS.md" \
  "$SCRIPT_DIR/plugin/rules/GEMINI.md" \
  "$GEMINI_CONFIG/skills.json" \
  "$GEMINI_CONFIG/plugins/opencode-compat/plugin.json" \
  "$GEMINI_CONFIG/plugins/opencode-compat/hooks.json"; do
  if [ ! -e "$f" ]; then
    echo "FAIL: missing $f" >&2
    exit 1
  fi
done

python3 -c '
import json, pathlib, sys
for p in [
    pathlib.Path(sys.argv[1]) / "skills.json",
    pathlib.Path(sys.argv[1]) / "plugin" / "plugin.json",
    pathlib.Path(sys.argv[1]) / "plugin" / "hooks.json",
]:
    json.loads(p.read_text(encoding="utf-8"))
    print("JSON OK:", p)
' "$SCRIPT_DIR"

checked=0
warns=0
check_size() {
  local rf="$1"
  [ -f "$rf" ] || return 0
  local sz
  sz=$(wc -c < "$rf")
  checked=$((checked + 1))
  if [ "$sz" -ge 24000 ]; then
    echo "WARN: $rf is ${sz} bytes (>= 24000 byte agy single-file cap)" >&2
    warns=$((warns + 1))
  else
    echo "SIZE OK: $rf = ${sz} bytes (< 24000)"
  fi
}

for rf in "$OPENCODE_ROOT/AGENTS.md" "$OPENCODE_ROOT/workspaces/AGENTS.md"; do
  check_size "$rf"
done

if [ -n "${OPENCODE_WORKSPACE:-}" ]; then
  WORKSPACE_DIR="$OPENCODE_WORKSPACE"
elif [ -d "/mnt/d/platform" ]; then
  WORKSPACE_DIR="/mnt/d/platform"
else
  WORKSPACE_DIR="$HOME/platform"
fi

if [ -d "$WORKSPACE_DIR" ]; then
  shopt -s nullglob
  for rf in "$WORKSPACE_DIR"/*/AGENTS.md; do
    [ -f "$rf" ] || continue
    check_size "$rf"
  done
  shopt -u nullglob
fi

echo "SIZE CHECK: ${checked} files checked, ${warns} warnings"

echo "INSTALL_OK"
