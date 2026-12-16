#!/usr/bin/env bash
# Smoke test for config versions: ETag/304, optimistic concurrency, history,
# rollback, and a parallel-update race. Starts its own API on a temp DB and a
# private port. Prints PASS/FAIL per check and exits non-zero on any failure.
set -u
cd "$(dirname "$0")/.."

TMP=$(mktemp -d)
ADDR=127.0.0.1:18081
B="http://$ADDR/api/v1"
FAILS=0

go build -o "$TMP/api" ./cmd/api || exit 1
FLEET_DB_PATH="$TMP/f.db" FLEET_HTTP_ADDR="$ADDR" "$TMP/api" >"$TMP/api.log" 2>&1 &
PID=$!
trap 'kill $PID 2>/dev/null; rm -rf "$TMP"' EXIT

up=0
for _ in $(seq 1 60); do
  if curl -sf "http://$ADDR/healthz" >/dev/null; then up=1; break; fi
  sleep 0.25
done
if [ "$up" -ne 1 ]; then echo "API did not start. Log:"; cat "$TMP/api.log"; exit 1; fi

# ---- helpers -------------------------------------------------------------
req() { # curl args; sets CODE and BODY, headers saved in $TMP/h
  : > "$TMP/b"   # curl leaves the file untouched when there is no body (304, 204)
  CODE=$(curl -s -o "$TMP/b" -D "$TMP/h" -w '%{http_code}' \
    -H 'X-User: alice' -H 'Content-Type: application/json' "$@")
  BODY=$(cat "$TMP/b")
}
hdr() { grep -i "^$1:" "$TMP/h" | head -1 | cut -d: -f2- | tr -d '\r' | sed 's/^ //'; }
ok()   { echo "PASS  $1"; }
bad()  { echo "FAIL  $1"; FAILS=$((FAILS + 1)); }
eq()   { if [ "$2" = "$3" ]; then ok "$1"; else bad "$1 (want '$2', got '$3')"; fi; }
has()  { case "$3" in *"$2"*) ok "$1" ;; *) bad "$1 (missing '$2')"; echo "      body: $3" ;; esac; }
cfg()  { echo "{\"capture_interval_s\":$1,\"light_mode\":\"auto\",\"upload_bandwidth_kbps\":512,\"night_mode\":{\"enabled\":true,\"start\":\"22:00\",\"end\":\"05:00\"}}"; }
env_() { echo "{\"config\":$1}"; }
put()  { # if-match-or-empty, envelope-json
  if [ -n "$1" ]; then req -X PUT "$B/devices/cam-01/config" -H "If-Match: $1" -d "$2"
  else req -X PUT "$B/devices/cam-01/config" -d "$2"; fi
}
cur()  { req "$B/devices/cam-01/config"; hdr ETag; }   # current ETag, quotes included

# ---- setup ---------------------------------------------------------------
req -X POST "$B/sites" -d '{"id":"offshore-1","name":"Offshore 1","timezone":"Europe/Oslo"}'
eq "setup: create site" 201 "$CODE"
req -X POST "$B/sites/offshore-1/devices" -d '{"id":"cam-01","name":"Bow","type":"camera"}'
eq "setup: create device" 201 "$CODE"

# ---- read path, ETag and 304 --------------------------------------------
echo; echo "--- read path"
req "$B/devices/cam-01/config"
eq  "GET config -> 200" 200 "$CODE"
eq  "ETag is \"1\"" '"1"' "$(hdr ETag)"
eq  "X-Device-Type is camera" camera "$(hdr X-Device-Type)"
has "Cache-Control no-cache" no-cache "$(hdr Cache-Control)"
req "$B/devices/cam-01/config" -H 'If-None-Match: "1"'
eq  "matching If-None-Match -> 304" 304 "$CODE"
eq  "304 carries ETag" '"1"' "$(hdr ETag)"
eq  "304 carries X-Device-Type" camera "$(hdr X-Device-Type)"
eq  "304 has no body" "" "$BODY"
req "$B/devices/cam-01/config" -H 'If-None-Match: W/"1"'
eq  "weak If-None-Match -> 304" 304 "$CODE"
req "$B/devices/cam-01/config" -H 'If-None-Match: "0", "1"'
eq  "If-None-Match list -> 304" 304 "$CODE"

# ---- update: preconditions and validation --------------------------------
echo; echo "--- update"
put "" "$(env_ "$(cfg 31)")"
eq "no If-Match -> 428" 428 "$CODE"
put 'abc' "$(env_ "$(cfg 31)")"
eq "malformed If-Match -> 400" 400 "$CODE"
put '"1"' '{"config":'"$(cfg 31)"',"bogus":1}'
eq "unknown envelope field -> 400" 400 "$CODE"
put '"1"' "$(env_ "$(cfg 2)")"
eq  "interval 2 -> 422" 422 "$CODE"
has "422 names config.capture_interval_s" config.capture_interval_s "$BODY"
put '"1"' "$(env_ '{"sampling_interval_s":10}')"
eq "sensor config on camera -> 422" 422 "$CODE"
LONG=$(printf 'a%.0s' $(seq 1 501))
put '"1"' '{"config":'"$(cfg 31)"',"message":"'"$LONG"'"}'
eq "message over 500 chars -> 422" 422 "$CODE"
req "$B/devices/cam-01/config"
eq "failed writes created no version" '"1"' "$(hdr ETag)"

put '"1"' '{"config":'"$(cfg 31)"',"message":"first change"}'
eq  "update from v1 -> 201" 201 "$CODE"
eq  "new ETag is \"2\"" '"2"' "$(hdr ETag)"
has "Location points at versions/2" /versions/2 "$(hdr Location)"
put '"2"' "$(env_ "$(cfg 31)")"
eq  "identical content -> 200 (no-op)" 200 "$CODE"
eq  "no-op did not create a version" '"2"' "$(cur)"

# ---- conflicts -----------------------------------------------------------
echo; echo "--- conflicts"
put '"1"' "$(env_ "$(cfg 32)")"
eq  "stale If-Match -> 409" 409 "$CODE"
has "409 code version_conflict" version_conflict "$BODY"
has "409 body carries current version 2" '"version":2' "$BODY"
put '"1"' "$(env_ "$(cfg 31)")"
eq  "stale + identical content -> 409, not 200" 409 "$CODE"
req "$B/devices/cam-01/config" -H 'If-None-Match: "1"'
eq  "stale If-None-Match -> 200 with new body" 200 "$CODE"
eq  "...and ETag \"2\"" '"2"' "$(hdr ETag)"

# ---- build history -------------------------------------------------------
for i in 32 33 34 35; do
  put "$(cur)" "$(env_ "$(cfg $i)")"
done
eq "sequential updates reached v6" '"6"' "$(cur)"

echo; echo "--- history"
ALL=""; BEFORE=""
for _ in $(seq 1 10); do
  req "$B/devices/cam-01/versions?limit=2${BEFORE:+&before=$BEFORE}"
  ALL="$ALL $(grep -o '"version":[0-9]*' "$TMP/b" | cut -d: -f2 | tr '\n' ' ')"
  NB=$(grep -o '"next_before":[0-9a-z]*' "$TMP/b" | cut -d: -f2)
  if [ -z "$NB" ] || [ "$NB" = null ]; then break; fi
  BEFORE=$NB
done
eq "pagination: newest first, no gaps, no duplicates" "6 5 4 3 2 1" "$(echo $ALL | xargs)"
req "$B/devices/cam-01/versions?limit=101"; eq "limit=101 -> 400" 400 "$CODE"
req "$B/devices/cam-01/versions?limit=0";   eq "limit=0 -> 400" 400 "$CODE"
req "$B/devices/cam-01/versions/3";         eq "GET versions/3 -> 200" 200 "$CODE"
req "$B/devices/cam-01/versions/99";        eq "GET versions/99 -> 404" 404 "$CODE"

# ---- race: parallel updates from the same base ---------------------------
echo; echo "--- concurrency (8 parallel updates from the same base)"
BASE=$(cur)
: > "$TMP/codes"; PIDS=""
for i in $(seq 1 8); do
  ( curl -s -o /dev/null -w '%{http_code}\n' -X PUT "$B/devices/cam-01/config" \
      -H 'X-User: alice' -H 'Content-Type: application/json' -H "If-Match: $BASE" \
      -d "$(env_ "$(cfg $((100 + i)))")" >> "$TMP/codes" ) &
  PIDS="$PIDS $!"
done
wait $PIDS   # not a bare "wait": that would also wait for the API server
eq "exactly one 201"  1 "$(grep -c '^201$' "$TMP/codes")"
eq "seven 409s"       7 "$(grep -c '^409$' "$TMP/codes")"
eq "exactly one new version" '"7"' "$(cur)"

# ---- rollback ------------------------------------------------------------
echo; echo "--- rollback"
req -X POST "$B/devices/cam-01/rollback" -d '{"to_version":1}'
eq "rollback without If-Match -> 428" 428 "$CODE"
req -X POST "$B/devices/cam-01/rollback" -H 'If-Match: "5"' -d '{"to_version":1}'
eq "rollback with stale If-Match -> 409" 409 "$CODE"
req -X POST "$B/devices/cam-01/rollback" -H "If-Match: $(cur)" -d '{"to_version":99}'
eq "rollback to missing version -> 404" 404 "$CODE"
req -X POST "$B/devices/cam-01/rollback" -H "If-Match: $(cur)" -d '{"to_version":0}'
eq "rollback to_version 0 -> 422" 422 "$CODE"
req -X POST "$B/devices/cam-01/rollback" -H "If-Match: $(cur)" -d '{"to_version":1}'
eq  "rollback to v1 -> 201" 201 "$CODE"
has "restored_from is 1" '"restored_from":1' "$BODY"
has "default message" "Rollback to v1" "$BODY"
eq  "history grew by one: ETag \"8\"" '"8"' "$(cur)"
req -X POST "$B/devices/cam-01/rollback" -H "If-Match: $(cur)" -d '{"to_version":1}'
eq "rollback to identical content -> 200 (no-op)" 200 "$CODE"
eq "no-op rollback created no version" '"8"' "$(cur)"
req "$B/devices/cam-01/versions/1"
has "v1 is untouched (interval 30)" '"capture_interval_s":30' "$BODY"

# ---- soft delete ---------------------------------------------------------
echo; echo "--- soft-deleted device"
req -X DELETE "$B/devices/cam-01";                         eq "delete device -> 204" 204 "$CODE"
req "$B/devices/cam-01/config";                            eq "GET config -> 404" 404 "$CODE"
put '"8"' "$(env_ "$(cfg 40)")";                           eq "PUT config -> 404" 404 "$CODE"
req "$B/devices/cam-01/versions";                          eq "GET versions -> 404" 404 "$CODE"

echo
if [ "$FAILS" -eq 0 ]; then echo "ALL CHECKS PASSED"; else echo "$FAILS CHECK(S) FAILED"; echo "--- server log tail"; tail -n 8 "$TMP/api.log"; fi
exit "$FAILS"
