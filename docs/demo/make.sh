#!/bin/sh
# Makes docs/demo.gif again, from start to end: the made-up repositories and
# worktrees (setup.sh), shots of their tabs in the Rex app (shoot.sh), and
# the GIF (record.sh). What it makes for the shots is removed at the end,
# even when a step fails; it stops before touching anything already there.
#
# Run it on the Mac whose Rex app shows the shots, and keep the Rex window
# on screen while it shoots (about a minute). It needs Chrome, and
# ImageMagick and ffmpeg on PATH or Nix to borrow them from.
#
#   ROOT       where the repositories are shown to be (~/src/github.com);
#              the pane headers show the paths under it
#   WORKTREES  where the plugin puts worktrees (~/.rex/worktrees)
#   CLIENT     the Rex app to shoot in, by its label in `rex client ls`
#              (the app on this Mac)
#   LAYOUT, DISMISS  passed to shoot.sh
#
# Usage: make.sh [OUT.gif]
set -eu
here=$(cd "$(dirname "$0")" && pwd)

# Borrow what is missing from Nix, once
if ! command -v magick >/dev/null || ! command -v ffmpeg >/dev/null; then
  [ -z "${MAKE_SH_IN_NIX:-}" ] || { echo "make.sh: no magick or ffmpeg" >&2; exit 1; }
  MAKE_SH_IN_NIX=1 exec nix shell nixpkgs#imagemagick nixpkgs#ffmpeg -c "$0" "$@"
fi

out=${1:-$here/../demo.gif}
root=${ROOT:-$HOME/src/github.com}
worktrees=${WORKTREES:-$HOME/.rex/worktrees}
client=${CLIENT:-$(rex client ls --json | jq -r \
  '[.clients[] | select(.info.kind == "app" and .principal.transport == "unix")][0].info.label // empty')}
[ -n "$client" ] || { echo "make.sh: no Rex app on this Mac" >&2; exit 1; }
session=rex-workspaces-demo

# The worktrees' names, as scene.html shows them
names=$(sed -n 's/^const FIRST = "\(.*\)", SECOND = "\(.*\)";$/\1 \2/p' "$here/scene.html")
[ -n "$names" ] || { echo "make.sh: no FIRST and SECOND in scene.html" >&2; exit 1; }

for p in "$root/acme" "$worktrees/acme/storefront"; do
  [ ! -e "$p" ] || { echo "make.sh: $p exists; move it away first" >&2; exit 1; }
done
if rex session inspect "$session" >/dev/null 2>&1; then
  echo "make.sh: a Rex session $session exists; end it first" >&2
  exit 1
fi

origins=$(mktemp -d)
cleanup() {
  set +e
  rex kill "$session" >/dev/null 2>&1
  rm -rf "$root/acme" "$worktrees/acme/storefront" "$origins"
  rmdir "$worktrees/acme" 2>/dev/null
}
trap cleanup EXIT

sh "$here/setup.sh" "$root" "$origins"
set --
for name in $names; do
  git -C "$root/acme/storefront" worktree add -q -b "$name" "$worktrees/acme/storefront/$name" main
  set -- "$@" "$worktrees/acme/storefront/$name"
done
rex new "$session" --cwd "$root/acme/storefront" >/dev/null

sh "$here/shoot.sh" "$session" "$client" "$root" "$@"
sh "$here/record.sh" "$out"
