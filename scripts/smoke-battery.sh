#!/bin/sh
# OSS_READINESS section 2 smoke battery: 10 fixed checks per city.
# Usage: scripts/smoke-battery.sh <slug> "<city hall address>"
# Run leadtime and coverage for the city first. Answers are printed for
# spot-checking against the live portal; the script asserts only that each
# query runs and returns something.
set -e
CITY="$1"; HALL="$2"
CW=${CW:-./civicwatch}
DB=$($CW coverage -city "$CITY" >/dev/null 2>&1; python3 -c "
import json
c = json.load(open('cities/$CITY.json'))
try:
    l = json.load(open('cities/$CITY.local.json'))
    c.update(l)
except FileNotFoundError:
    pass
print(c.get('db_path') or 'data/$CITY.db')")
echo "== battery for $CITY (db: $DB) =="
echo "-- 1. most recent meeting"
sqlite3 "$DB" "SELECT substr(start,1,10), title FROM meetings ORDER BY start DESC LIMIT 1;"
echo "-- 2. keyword search returns packets"
$CW search -city "$CITY" -n 2 "ordinance" | head -4
echo "-- 3. top 5 projects by mentions"
sqlite3 "$DB" "SELECT count(DISTINCT meeting_id) n, max(value) FROM entities WHERE kind='project' GROUP BY norm ORDER BY n DESC LIMIT 5;"
echo "-- 4. largest tagged money in the 1M-500M band"
sqlite3 "$DB" "SELECT value, context_tag, substr((SELECT start FROM meetings WHERE id=meeting_id),1,10) FROM entities WHERE kind='money' AND amount BETWEEN 1000000 AND 500000000 ORDER BY amount DESC LIMIT 1;"
echo "-- 5. most recent denial or tabling with vote"
sqlite3 "$DB" "SELECT substr(m.start,1,10), d.disposition, d.vote_for||'-'||d.vote_against, substr(d.source_span,1,90) FROM decisions d JOIN meetings m ON m.id=d.meeting_id WHERE d.disposition IN ('denied','tabled') ORDER BY m.start DESC LIMIT 1;"
echo "-- 6. lead-time median (from report)"
grep -m1 "Median lead time" "reports/$CITY/agenda-leadtime.md" 2>/dev/null || echo "leadtime report missing"
echo "-- 7. a named development's timeline (top project)"
TOP=$(sqlite3 "$DB" "SELECT norm FROM entities WHERE kind='project' GROUP BY norm ORDER BY count(DISTINCT meeting_id) DESC LIMIT 1;")
sqlite3 "$DB" "SELECT substr(m.start,1,10), substr(m.title,1,50) FROM entities e JOIN meetings m ON m.id=e.meeting_id WHERE e.kind='project' AND e.norm='$TOP' GROUP BY m.id ORDER BY m.start LIMIT 5;"
echo "   (project: $TOP, first 5 of its meetings)"
echo "-- 8. decisions by disposition"
sqlite3 "$DB" "SELECT disposition, count(*) FROM decisions GROUP BY disposition ORDER BY 2 DESC;"
echo "-- 9. near city hall"
$CW near -city "$CITY" -radius 0.5mi "$HALL" | head -5
echo "-- 10. coverage report first lines"
head -12 "reports/$CITY/coverage.md"
echo "== battery complete for $CITY =="
