#!/bin/sh
# Runs the tests of the Lua part, or only the files named (test/run.sh facts).
# Needs Lua 5.1 (or LuaJIT, or the one in $LUA), Go, Git, Perl and lsof, but no
# Rex: support.lua stands in for it. Everything else is real, the CLI built
# from this repository included, in a directory removed afterwards.
set -eu
cd "$(dirname "$0")"

lua=${LUA:-}
for name in lua5.1 luajit lua; do
  [ -n "$lua" ] || lua=$(command -v "$name" || true)
done
[ -n "$lua" ] || {
  echo "no Lua found; set LUA" >&2
  exit 1
}

# Git prints real paths, so no symlinks (/var on macOS)
TMP=$(cd "$(mktemp -d)" && pwd -P)
trap 'rm -rf "$TMP"' EXIT
# Commits are made as you, but not signed, which may ask for something
export GIT_CONFIG_GLOBAL="${GIT_CONFIG_GLOBAL:-$HOME/.gitconfig}"
export GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=commit.gpgsign GIT_CONFIG_VALUE_0=false
export TMP HOME="$TMP/home" SHELL=/bin/sh
mkdir "$HOME"
(cd .. && go build -o "$TMP/bin/rex-workspaces" .)
# The watchers the plugin starts must not reach a real Rex
printf '#!/bin/sh\necho "no Rex in the tests" >&2\nexit 1\n' >"$TMP/bin/rex"
chmod +x "$TMP/bin/rex"
PATH="$TMP/bin:$PATH"
unset CLAUDE_CONFIG_DIR CODEX_HOME COPILOT_HOME GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE

if [ $# -eq 0 ] && command -v shellcheck >/dev/null; then
  shellcheck run.sh ../lua/rex-workspaces/scripts/*.sh
fi
"$lua" main.lua "$@"
