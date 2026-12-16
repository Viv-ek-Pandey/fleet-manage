#!/usr/bin/env bash
# Smoke test for sites and devices CRUD. Starts its own API on a temp DB and a
# private port, so it cannot clash with anything already running.
set -u
cd "$(dirname "$0")/.."

TMP=$(mktemp -d)
ADDR=127.0.0.1:18080
B="http://$ADDR/api/v1"

go build -o "$TMP/api" ./cmd/api || exit 1
FLEET_DB_PATH="$TMP/f.db" FLEET_HTTP_ADDR="$ADDR" "$TMP/api" >"$TMP/api.log" 2>&1 &
PID=$!
trap 'kill $PID 2>/dev/null; rm -rf "$TMP"' EXIT

up=0
for _ in $(seq 1 60); do
  if curl -sf "http://$ADDR/healthz" >/dev/null; then up=1; break; fi
  sleep 0.25
done
if [ "$up" -ne 1 ]; then
  echo "API did not start. Log:"; cat "$TMP/api.log"; exit 1
fi

# call "<label>" <curl args...>   (sends X-User and JSON content type)
call() {
  echo; echo "=== $1"; shift
  curl -si -H 'X-User: alice' -H 'Content-Type: application/json' "$@"
  echo
}

call "create site (expect 201)" \
  "$B/sites" -d '{"id":"offshore-1","name":"Offshore 1","timezone":"Europe/Oslo"}'
call "create camera (expect 201)" \
  "$B/sites/offshore-1/devices" -d '{"id":"cam-01","name":"Bow","type":"camera"}'
call "sensor with camera config (expect 422, config.* paths)" \
  "$B/sites/offshore-1/devices" -d '{"id":"s-01","name":"S","type":"sensor","config":{"capture_interval_s":30}}'
call "get device (expect current_version 1 and a current object)" \
  "$B/devices/cam-01"
call "unknown body field (expect 400)" \
  "$B/sites" -d '{"id":"x","name":"X","timezone":"UTC","extra":1}'
call "bad timezone (expect 422 on timezone)" \
  "$B/sites" -d '{"id":"x","name":"X","timezone":"Mars/Base"}'

echo; echo "=== missing X-User (expect 400)"
curl -si -X POST "$B/sites" -d '{}'; echo
echo; echo "=== PATCH on /sites (expect 405 with Allow header)"
curl -si -X PATCH "$B/sites"; echo
echo; echo "=== unknown route (expect 404 problem+json)"
curl -si "$B/nope"; echo

call "delete site that has devices (expect 409 site_not_empty)" \
  -X DELETE "$B/sites/offshore-1"
call "delete device (expect 204)" \
  -X DELETE "$B/devices/cam-01"
call "get deleted device (expect 404)" \
  "$B/devices/cam-01"
call "re-create the same id (expect 409 already_exists)" \
  "$B/sites/offshore-1/devices" -d '{"id":"cam-01","name":"x","type":"camera"}'
call "delete site now (expect 204)" \
  -X DELETE "$B/sites/offshore-1"

echo; echo "=== done. Server log tail:"
tail -n 5 "$TMP/api.log"
