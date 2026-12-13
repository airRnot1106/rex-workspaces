#!/bin/sh
# Records scene.html as docs/demo.gif: each frame is drawn by headless Chrome
# at its moment (scene.html?t=...), and ffmpeg makes the GIF from them.
# Frames are drawn at twice the size of the stage, as on a Retina screen, and
# scaled down to WIDTH, so the text stays sharp when GitHub shows the GIF at
# half its width.
# Usage: record.sh [OUT.gif]. FPS (default 12), JOBS (default 8) and WIDTH
# (default 1600) can be set.
set -eu
here=$(cd "$(dirname "$0")" && pwd)
out=${1:-$here/../demo.gif}
fps=${FPS:-12}
jobs=${JOBS:-8}
width=${WIDTH:-1600}
chrome=${CHROME:-"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"}
ffmpeg=${FFMPEG:-ffmpeg}

# The length of the scene, from its own timeline
end=$(sed -n 's/^ *end: \([0-9.]*\),$/\1/p' "$here/scene.html")
[ -n "$end" ] || { echo "record.sh: no end in scene.html" >&2; exit 1; }
frames=$(awk -v e="$end" -v f="$fps" 'BEGIN { printf "%d", e * f }')

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
i=0
while [ "$i" -lt "$frames" ]; do
  printf '%05d %s\n' "$i" "$(awk -v i="$i" -v f="$fps" 'BEGIN { printf "%.4f", i / f }')"
  i=$((i + 1))
done | xargs -P "$jobs" -L 1 sh -c '
  # $1 and $2 are the directories, $3 the frame and $4 its time from the line.
  # Chrome now and then exits without a screenshot, or hangs, when many run
  # at once, so a frame is given 30 seconds and tried up to three times.
  for try in 1 2 3; do
    perl -e "alarm 30; exec @ARGV" "$0" --headless=new --disable-gpu --hide-scrollbars --allow-file-access-from-files \
      --user-data-dir="$1/profile-$3" --window-size=1280,832 --force-device-scale-factor=2 --virtual-time-budget=2000 \
      --screenshot="$1/$3.png" "file://$2/scene.html?t=$4" 2>/dev/null
    rm -rf "$1/profile-$3"
    [ -s "$1/$3.png" ] && break
  done
' "$chrome" "$tmp" "$here"
count=$(ls "$tmp"/*.png 2>/dev/null | wc -l | tr -d ' ')
[ "$count" -eq "$frames" ] || { echo "record.sh: $count of $frames frames drawn" >&2; exit 1; }

"$ffmpeg" -v error -y -framerate "$fps" -i "$tmp/%05d.png" \
  -vf "scale=$width:-1:flags=lanczos,split[a][b];[a]palettegen=max_colors=128:stats_mode=diff[p];[b][p]paletteuse=dither=bayer:bayer_scale=4:diff_mode=rectangle" \
  "$out"
echo "$out"
