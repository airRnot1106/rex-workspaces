#!/usr/bin/env bash
# Check that the Rex server this runs against answers as it did when
# internal/watch/testdata/rex was captured: the output schemas of the methods
# internal/watch/rex.go calls, as rex api describe gives them, and the API
# revision. It only reads, so it is quick; when it finds a difference, capture
# again with scripts/rex-fixtures.sh and run the tests. Events have no schema to
# compare; capture again to see theirs.
#
# With --write, it writes what it compares with instead.
set -euo pipefail

# Never start a Rex server that is not running
rex() { command rex --autostart=false "$@"; }

root="$(cd "$(dirname "$0")/.." && pwd)"
write=
if [ "${1:-}" = --write ]; then
	write=1
	shift
fi
dir="${1:-$root/internal/watch/testdata/rex}"
methods=(server.status session.list_blocks target.resolve)

now="$(mktemp -d)"
trap 'rm -rf "$now"' EXIT
for m in "${methods[@]}"; do
	# Only the output schema: the rest is Rex's own description of the method
	rex api describe "$m" | awk '/^Output schema:/ { on = 1 } on && /^[A-Z][A-Za-z ]+:$/ && !/^Output schema:/ { exit } on' >"$now/$m.describe"
done
rex api call server.status | jq -r .api_revision >"$now/api_revision"

if [ -n "$write" ]; then
	mkdir -p "$dir"
	cp "$now"/* "$dir/"
	exit 0
fi

status=0
for f in "$now"/*; do
	if ! diff -u "$dir/$(basename "$f")" "$f"; then
		status=1
	fi
done
if [ "$status" -ne 0 ]; then
	echo "Rex answers differently from when internal/watch/testdata/rex was captured; run scripts/rex-fixtures.sh and the tests" >&2
else
	echo "Rex answers as it did when internal/watch/testdata/rex was captured"
fi
exit "$status"
