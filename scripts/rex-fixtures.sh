#!/usr/bin/env bash
# Capture what the watcher reads from Rex, into internal/watch/testdata/rex, from
# the Rex server this runs against: rex api call for the methods
# internal/watch/rex.go calls, and rex events --json while a session of its own
# opens a tab, splits it, closes the tab and ends. The session is made for this
# and killed at the end; no other session is touched.
#
# Every field is kept, so that a renamed or dropped one shows in the diff, but
# not the values: IDs become fixed ones of the same form, and every other string
# but a few enumerations (type, status, kind, flavor, creator_name, placement) becomes "redacted".
# Read the diff before committing it all the same.
#
# It also writes what scripts/rex-check.sh compares with.
set -euo pipefail

# Never start a Rex server that is not running
rex() { command rex --autostart=false "$@"; }

root="$(cd "$(dirname "$0")/.." && pwd)"
out="${1:-$root/internal/watch/testdata/rex}"
raw="$(mktemp -d)"
trap 'rm -rf "$raw"' EXIT

sess=$(rex new rex-workspaces-fixtures --json --shell=none -- sleep 300 | jq -r .session_id)
cleanup() {
	rex kill "$sess" >/dev/null 2>&1 || true
	[ -n "${events:-}" ] && kill "$events" 2>/dev/null || true
	rm -rf "$raw"
}
trap cleanup EXIT

rex events -s "$sess" --json >"$raw/events.jsonl" &
events=$!
sleep 1

tab=$(rex window new tab -s "$sess" --focus=false --json --shell=none -- sleep 300)
window=$(jq -r .window_id <<<"$tab")
block=$(jq -r '.block_ids[0]' <<<"$tab")
rex split -s "$sess" -b "$block" --focus=false --shell=none -- sleep 300 >/dev/null
sleep 1

rex api call server.status >"$raw/server.status.json"
rex api call -s "$sess" session.list_blocks >"$raw/session.list_blocks.json"
rex api call target.resolve "$(jq -nc --arg q "$block" '{kinds: ["block"], queries: [$q]}')" >"$raw/target.resolve.block.json"
rex api call target.resolve "$(jq -nc --arg q "$window" '{kinds: ["window"], queries: [$q]}')" >"$raw/target.resolve.window.json"
rex api call target.resolve '{"kinds":["window"],"queries":["window:01a20000-0000-7000-8000-000000000000"]}' >"$raw/target.resolve.not_found.json"

rex window close -s "$sess" "$window" >/dev/null
sleep 1
rex kill "$sess" >/dev/null
sleep 2
kill "$events" 2>/dev/null || true
wait "$events" 2>/dev/null || true
events=

# The IDs, the same one to the same value across all files, in the order seen
perl -i -pe '
	BEGIN { our %seen; our $n = 0 }
	s{\b([a-z]+:)?[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\b}{
		$seen{$&} //= sprintf("%s00000000-0000-7000-8000-%012d", $1 // "", ++$n)
	}ge
' "$raw"/*

# The strings but the IDs and the enumerations
# shellcheck disable=SC2016 # jq's own $k
redact='
	def keep: ["type", "status", "kind", "flavor", "creator_name", "placement"];
	def id: test("^([a-z]+:)?00000000-0000-7000-8000-");
	walk(
		if type == "object" then
			with_entries(.key as $k
				| if (.value | type) == "string" and ((keep | index($k)) or (.value | id) | not)
				then .value = "redacted" else . end)
		elif type == "array" then
			map(if type == "string" and (id | not) then "redacted" else . end)
		else . end
	)
'
mkdir -p "$out"
for f in "$raw"/*.json; do
	jq "$redact" "$f" >"$out/$(basename "$f")"
done
jq -c "$redact" "$raw/events.jsonl" >"$out/events.jsonl"
# What scripts/rex-check.sh compares a Rex with
"$root/scripts/rex-check.sh" --write "$out"
echo "wrote $out"
