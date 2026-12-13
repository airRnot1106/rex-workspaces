#!/bin/sh
# Shoots what the demo's tabs show, in the Rex app on this Mac, into shots/:
# the panes' part of the window (right of the sidebar) at 2x, which
# scene.html puts under its own sidebar and pickers.
#
#   api.png, storefront.png  a shell in each repository's main checkout
#   <worktree>.png           a new worktree's tab: Claude Code just started,
#                            and the panes layout.sh adds around it
#
# Each tab is opened in SESSION, shown in the app, shot, and closed. For the
# shots, the app's window is made the size of scene.html's (1200 x 740
# points); its size and what it showed are put back at the end. Keep the
# Rex window on screen while it runs: macOS cannot shoot a hidden window.
#
# make.sh runs it with all it needs; on its own, it needs ImageMagick
# (nix shell nixpkgs#imagemagick -c ./shoot.sh ...).
# Usage: shoot.sh SESSION CLIENT DIR WORKTREE...
#   CLIENT    the app's label in `rex client ls`, on this Mac
#   DIR       a directory with acme/api and acme/storefront, as they are to
#             be shown: the pane headers show their paths
#   WORKTREE  worktrees of acme/storefront, named as they are to be shown
# LAYOUT names another file than layout.sh for a worktree's panes. DISMISS
# is a text to click in Claude Code before the shot, to close a band a mod
# of the recording Mac draws there.
set -eu
session=${1:?usage: shoot.sh SESSION CLIENT DIR WORKTREE...}
client=${2:?usage: shoot.sh SESSION CLIENT DIR WORKTREE...}
dir=${3:?usage: shoot.sh SESSION CLIENT DIR WORKTREE...}
shift 3
for d in "$dir/acme/api" "$dir/acme/storefront" "$@"; do
  [ -d "$d" ] || { echo "shoot.sh: no $d" >&2; exit 1; }
done
here=$(cd "$(dirname "$0")" && pwd)
out=$here/shots
mkdir -p "$out"

r() { rex -s "$session" "$@"; }
app() { rex -C "$client" "$@"; }

# What the app shows now, to put back
was_session=$(rex client ls --json | jq -r --arg c "$client" \
  '.clients[] | select(.info.label == $c) | .session_ids[0]')
was_window=$(rex -s "$was_session" window ls --json | jq -r .active_window_id)
# A window in full screen cannot be resized, so it leaves full screen first
rexwin() { osascript -e "tell application \"System Events\" to tell process \"Rex\" to $1"; }
was_full=$(rexwin 'get value of attribute "AXFullScreen" of window 1')
was_frame=$(rexwin 'get {position, size} of window 1' | tr -d ' ')
restore() {
  set +e
  if [ "$was_full" = true ]; then
    # Asked while the window still moves, it may not go; ask until it has
    for _ in 1 2 3 4 5; do
      rexwin 'set value of attribute "AXFullScreen" of window 1 to true' >/dev/null
      sleep 2
      [ "$(rexwin 'get value of attribute "AXFullScreen" of window 1')" = true ] && break
    done
  else
    rexwin "set position of window 1 to {$(echo "$was_frame" | cut -d, -f1,2)}" >/dev/null
    rexwin "set size of window 1 to {$(echo "$was_frame" | cut -d, -f3,4)}" >/dev/null
  fi
  app "do" session.select session_id="$was_session" window_id="$was_window" >/dev/null 2>&1
}
trap restore EXIT
if [ "$was_full" = true ]; then
  rexwin 'set value of attribute "AXFullScreen" of window 1 to false' >/dev/null
  sleep 2
fi
rexwin 'set position of window 1 to {80, 80}' >/dev/null
rexwin 'set size of window 1 to {1200, 740}' >/dev/null
sleep 1
[ "$(rexwin 'get size of window 1' | tr -d ' ')" = 1200,740 ] || { echo "shoot.sh: can't make the Rex window 1200 x 740" >&2; exit 1; }

# The Rex window's number, for screencapture
window_number() {
  osascript -l JavaScript -e '
    ObjC.import("CoreGraphics");
    const list = ObjC.deepUnwrap(ObjC.castRefToObject($.CGWindowListCopyWindowInfo($.kCGWindowListOptionOnScreenOnly, 0)));
    const w = list.find((w) => w.kCGWindowOwnerName === "Rex" && w.kCGWindowLayer === 0);
    w ? w.kCGWindowNumber : "";'
}

screen() { r capture -b "$1"; }
wait_for() { # block, pattern, seconds
  i=0
  until screen "$1" | grep -q -- "$2"; do
    i=$((i + 1))
    [ "$i" -lt "$3" ] || { echo "shoot.sh: no \"$2\" in $1" >&2; exit 1; }
    sleep 1
  done
}

# Clicks a text on a block's screen with the mouse, as SGR mouse reports
click() { # block, text
  at=$(screen "$1" | python3 -c '
import sys, unicodedata
want = sys.argv[1]
for row, line in enumerate(sys.stdin.read().split("\n"), 1):
    i = line.find(want)
    if i >= 0:
        col = sum(2 if unicodedata.east_asian_width(c) in "WF" else 1 for c in line[:i]) + 1
        print(row, col)
        break
' "$2")
  [ -n "$at" ] || return 0
  set -- "$1" $at
  r block send -b "$1" "$(printf '\033[<0;%d;%dM\033[<0;%d;%dm' "$3" "$2" "$3" "$2")" >/dev/null
}

shoot() { # window id, name
  app "do" session.select session_id="$(r window ls --json | jq -r .session_id)" window_id="$1" >/dev/null
  # Notices the app shows (one from a click on a link, say) are not the demo's
  for _ in 1 2 3; do app "do" client.notice.dismiss >/dev/null 2>&1 || true; done
  sleep 2
  n=$(window_number)
  [ -n "$n" ] || { echo "shoot.sh: the Rex window is not on screen" >&2; exit 1; }
  screencapture -x -o -l"$n" "$out/$2.full.png"
  # The sidebar is 294 points wide; scene.html draws its own
  size=$(sips -g pixelWidth -g pixelHeight "$out/$2.full.png" | awk '/pixel/ { printf "%s ", $2 }')
  [ "$size" = "2400 1480 " ] || { echo "shoot.sh: the shot is $size, not 2400 x 1480" >&2; exit 1; }
  # Out of full screen the window's ground lets the desktop through, so it is
  # painted the color it has in full screen, the sidebar's
  magick "$out/$2.full.png" -crop 1812x1480+588+0 +repage \
    -fuzz 3% -fill "#171820" -draw "color 900,4 floodfill" "$out/$2.png"
  rm "$out/$2.full.png"
}

close_window() { r window close "$1" >/dev/null 2>&1 || true; }

# A shell, in a tab of its own
shell_tab() { # name, directory
  res=$(r window new "shot-$1" -c "$2" --json)
  w=$(echo "$res" | jq -r .window_id)
  b=$(echo "$res" | jq -r '.block_ids[0]')
  wait_for "$b" '\$' 20
  sleep 1
  shoot "$w" "$1"
  close_window "$w"
}

# Claude Code as someone might have it set up: a status line with the
# repository, the branch and the model
settings=$(jq -cn --arg c "sh $here/statusline.sh" '{statusLine: {type: "command", command: $c}}')

# shellcheck source=layout.sh
. "${LAYOUT:-$here/layout.sh}"

worktree_tab() { # worktree
  wt=$1
  name=$(basename "$wt")
  res=$(r window new "shot-$name" -c "$wt" --json -- sh -c 'sleep 2; exec claude --settings "$1"' sh "$settings")
  w=$(echo "$res" | jq -r '.window_id')
  claude=$(echo "$res" | jq -r '.block_ids[0]')
  lay_out "$wt" "$claude"
  wait_for "$claude" "❯" 40
  # Claude Code asks once whether to trust a new folder, with "No, exit"
  # chosen; the choice below it trusts it
  if screen "$claude" | grep -q "trust this folder"; then
    r block send-key -b "$claude" down >/dev/null
    sleep 0.5
    r block send-key -b "$claude" enter >/dev/null
    wait_for "$claude" "Claude Code v" 40
    wait_for "$claude" "❯" 40
  fi
  [ -z "${DISMISS:-}" ] || click "$claude" "$DISMISS"
  sleep 3
  shoot "$w" "$name"
  close_window "$w"
}

shell_tab api "$dir/acme/api"
shell_tab storefront "$dir/acme/storefront"
for wt in "$@"; do worktree_tab "$wt"; done
ls -l "$out"
