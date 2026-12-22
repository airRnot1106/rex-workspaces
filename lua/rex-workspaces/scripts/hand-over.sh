#!/bin/sh
# Runs an action on the session's host, for the app that owns the pane the
# key was pressed in. It runs in a terminal that is in no tab, as it may wait
# for an answer; only an error opens a tab, to be read.
# compat(rex<1.0.2): see needs_hand_over in host.lua.
# $1: that pane, $2: a label for the tab, the rest: the action.
# shellcheck disable=SC2016 # expanded by the sh in the tab

pane=$1 label=$2
shift 2
app=$(rex block inspect "$pane" --json | sed -n 's/.*"owner": *"\(client:[^"]*\)".*/\1/p')

fail() {
  rex window new "$label" -- sh -c 'printf "%s\n" "$1"; exec "${SHELL:-sh}"' rex-workspaces "$1"
  exit
}

errors=$(mktemp) || fail "rex-workspaces: can't make a temporary file"
trap 'rm -f "$errors"' EXIT
result=$(rex ${app:+-C "$app"} "do" --json "$@" 2>"$errors") || fail "$(cat "$errors")"

# The action runs as a client of rex do's own, which has no screen, so it
# leaves showing what it opened to this. It returns nothing when cancelled.
id() { printf '%s\n' "$result" | sed -n 's/.*"'"$1"'": *"\('"$2"':[^"]*\)".*/\1/p' | head -n 1; }
session=$(id session_id session) window=$(id window_id window)
[ -n "$app" ] && [ -n "$session" ] || exit 0
err=$(rex -C "$app" "do" session.select session_id="$session" ${window:+window_id="$window"} 2>&1 >/dev/null) ||
  fail "$err"
