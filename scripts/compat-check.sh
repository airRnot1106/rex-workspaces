#!/usr/bin/env bash
# Fail when code for a Rex this no longer supports is still here. Such code is
# marked, on each place that goes with it, with
#   compat(rex<X.Y.Z): why, and what to drop
# where X.Y.Z is the first Rex server that does not need it. Once MIN_REX, the
# oldest Rex server supported, is X.Y.Z or later, the marked code has to go.
# With --list, print the marks instead.
set -euo pipefail
cd "$(dirname "$0")/.."

marks=$(git grep -n --untracked 'compat(rex' -- . ':!scripts/compat-check.sh' ':!README.md' || true)
if [ "${1:-}" = --list ]; then
  [ -z "$marks" ] || printf '%s\n' "$marks"
  exit
fi

failed=0
fail() {
  echo "compat-check: $1" >&2
  failed=1
}

min=$(cat MIN_REX)
[[ $min =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || {
  fail "MIN_REX is not X.Y.Z: $min"
  exit 1
}
grep -qF -- "- Rex $min or later" README.md || fail "README.md does not say \"Rex $min or later\", as MIN_REX does"

while IFS= read -r mark; do
  [ -n "$mark" ] || continue
  if ! [[ $mark =~ compat\(rex\<([0-9]+\.[0-9]+\.[0-9]+)\) ]]; then
    fail "not compat(rex<X.Y.Z): $mark"
  elif [ "$(printf '%s\n' "${BASH_REMATCH[1]}" "$min" | sort -V | tail -n 1)" = "$min" ]; then
    fail "not needed since Rex $min is the oldest supported: $mark"
  fi
done <<<"$marks"
exit "$failed"
