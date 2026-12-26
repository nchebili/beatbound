#!/usr/bin/env bash
# Run the offline fictional weekend end-to-end. Real user exports still require
# a manual approval; the yes/no inputs below only exercise a temporary fixture.
set -euo pipefail

cd "$(dirname "$0")/.."
demo=$(mktemp -d)
trap 'rm -rf "$demo"' EXIT
go build -o "$demo/beatbound" ./cmd/beatbound
bin="$demo/beatbound"
session="$demo/session"

echo '1. Find a feasible weekend (fictional events)'
"$bin" -input examples/weekend.json -session-dir "$session" >"$demo/first.txt" 2>"$demo/first.log"
cat "$demo/first.txt" "$demo/first.log"
grep -q 'Day Session (fictional)' "$demo/first.txt"
! grep -q 'After Hours (fictional)' "$demo/first.txt" || exit 1
grep -q 'Mecatl: call FindEvents' "$demo/first.log"
grep -q 'Mecatl: call PlanRoute' "$demo/first.log"

echo
echo '2. Restart the process and refresh the saved itinerary'
"$bin" -input examples/weekend-refreshed.json -session-dir "$session" >"$demo/second.txt" 2>"$demo/second.log"
cat "$demo/second.txt" "$demo/second.log"
grep -q 'After Hours (fictional)' "$demo/second.txt"
grep -q 'Late Groove (fictional)' "$demo/second.txt"
grep -q 'Resumed saved session' "$demo/second.log"
grep -q 'Removed Day Session (fictional): not in refreshed event input' "$demo/second.log"

echo
echo '3. Test denial of a local export (scripted no)'
printf 'no\n' | "$bin" -input examples/weekend-refreshed.json -session-dir "$session" -export "$demo/weekend.ics" >"$demo/denied.txt" 2>"$demo/denied.log"
cat "$demo/denied.log"
test ! -e "$demo/weekend.ics"
grep -q 'approval requested for ExportItinerary' "$demo/denied.log"
grep -q 'Export declined' "$demo/denied.log"

echo
echo '4. Test approval of a fictional temporary export (scripted yes)'
printf 'yes\n' | "$bin" -input examples/weekend-refreshed.json -session-dir "$session" -export "$demo/weekend.ics" >"$demo/approved.txt" 2>"$demo/approved.log"
cat "$demo/approved.log"
grep -q 'approval requested for ExportItinerary' "$demo/approved.log"
grep -q 'Exported itinerary' "$demo/approved.log"
test "$(grep -c '^BEGIN:VEVENT' "$demo/weekend.ics")" = 2
grep -q '^DTSTART:20270206T040000Z' "$demo/weekend.ics"
echo
echo 'Demo passed. Temporary session and calendar files will be removed.'
