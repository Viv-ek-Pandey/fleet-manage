#!/usr/bin/env bash
# Rehearses the reviewers' live test with real binaries, on a laptop:
# apply -> API outage -> recovery without restarting the agent ->
# agent restart while the API is down -> clean SIGTERM.
# Starts its own API and agent on a temp DB and state dir. Takes about 45 seconds.
set -u
cd "$(dirname "$0")/.."

TMP=$(mktemp -d)
ADDR=127.0.0.1:18082
B="http://$ADDR/api/v1"
STATE="$TMP/state"; mkdir -p "$STATE"
FAILS=0
API_PID=""; AGENT_PID=""

go build -o "$TMP/api" ./cmd/api   || exit 1
go build -o "$TMP/agent" ./cmd/agent || exit 1

cleanup() {
  if [ -n "$AGENT_PID" ]; then kill "$AGENT_PID" 2>/dev/null; fi
  if [ -n "$API_PID" ];   then kill "$API_PID" 2>/dev/null; fi
  rm -rf "$TMP"
}
trap cleanup EXIT

# ---- helpers -------------------------------------------------------------
ok()  { echo "PASS  $1"; }
bad() { echo "FAIL  $1"; FAILS=$((FAILS + 1)); }
eq()  { if [ "$2" = "$3" ]; then ok "$1"; else bad "$1 (want '$2', got '$3')"; fi; }

waitfor() { # label seconds command...
  local label=$1 secs=$2; shift 2
  local end=$((SECONDS + secs))
  while [ "$SECONDS" -lt "$end" ]; do
    if "$@" >/dev/null 2>&1; then ok "$label"; return 0; fi
    sleep 0.2
  done
  bad "$label (timed out after ${secs}s)"; return 1
}

api_up()      { curl -sf "http://$ADDR/healthz"; }
agent_alive() { kill -0 "$AGENT_PID" 2>/dev/null; }
# The agent logs one "applied ... version=N" line per apply (any slog layout).
applied()     { grep -E 'applied' "$TMP/agent.log" | grep -Eq "version[\"=: ]+$1([^0-9]|\$)"; }
state_ver()   { grep -o '"version": *[0-9]*' "$STATE/applied.json" 2>/dev/null | grep -o '[0-9]*$' | head -1; }

start_api() {
  FLEET_DB_PATH="$TMP/f.db" FLEET_HTTP_ADDR="$ADDR" "$TMP/api" >>"$TMP/api.log" 2>&1 &
  API_PID=$!
  waitfor "API is up" 10 api_up
}
stop_api() { kill -TERM "$API_PID" 2>/dev/null; wait "$API_PID" 2>/dev/null; API_PID=""; }

start_agent() {
  FLEET_API_URL="http://$ADDR" FLEET_DEVICE_ID=cam-01 FLEET_STATE_DIR="$STATE" \
  FLEET_POLL_INTERVAL=1s FLEET_BACKOFF_BASE=200ms FLEET_BACKOFF_MAX=2s FLEET_HTTP_TIMEOUT=2s \
    "$TMP/agent" >>"$TMP/agent.log" 2>&1 &
  AGENT_PID=$!
}

put() { # base_version interval -> prints HTTP status
  curl -s -o /dev/null -w '%{http_code}' -X PUT "$B/devices/cam-01/config" \
    -H 'X-User: demo' -H 'Content-Type: application/json' -H "If-Match: \"$1\"" \
    -d "{\"config\":{\"capture_interval_s\":$2,\"light_mode\":\"auto\",\"upload_bandwidth_kbps\":512,\"night_mode\":{\"enabled\":true,\"start\":\"22:00\",\"end\":\"05:00\"}}}"
}

# ---- 1. normal operation -------------------------------------------------
echo "--- 1. normal operation"
start_api
curl -s -o /dev/null -X POST "$B/sites" -H 'X-User: demo' -H 'Content-Type: application/json' \
  -d '{"id":"offshore-1","name":"Offshore 1","timezone":"Europe/Oslo"}'
curl -s -o /dev/null -X POST "$B/sites/offshore-1/devices" -H 'X-User: demo' -H 'Content-Type: application/json' \
  -d '{"id":"cam-01","name":"Bow","type":"camera"}'
start_agent
waitfor "agent applies version 1" 10 applied 1
eq "state file holds version 1" 1 "$(state_ver)"
eq "operator change -> 201" 201 "$(put 1 31)"
waitfor "agent applies version 2" 10 applied 2

# ---- 2. API outage -------------------------------------------------------
echo; echo "--- 2. API outage (6 seconds)"
stop_api
L0=$(wc -l < "$TMP/agent.log")
sleep 6
L1=$(wc -l < "$TMP/agent.log")
if agent_alive; then ok "agent still running"; else bad "agent exited during the outage"; fi
eq "state file unchanged (still version 2)" 2 "$(state_ver)"
GROWTH=$((L1 - L0))
if [ "$GROWTH" -lt 60 ]; then ok "no hot loop ($GROWTH log lines in 6s)"; else bad "log grew by $GROWTH lines in 6s: hot loop?"; fi

# ---- 3. recovery without restarting the agent ----------------------------
echo; echo "--- 3. API returns"
start_api
eq "operator change -> 201" 201 "$(put 2 32)"
waitfor "agent applies version 3 without a restart" 15 applied 3

# ---- 4. agent restart while the API is down ------------------------------
echo; echo "--- 4. restart the agent while the API is down"
SECONDS=0
kill -TERM "$AGENT_PID" 2>/dev/null; wait "$AGENT_PID" 2>/dev/null; RC=$?
if [ "$SECONDS" -le 3 ]; then ok "agent stopped within 3s of SIGTERM"; else bad "slow shutdown: ${SECONDS}s"; fi
eq "agent exit status on SIGTERM" 0 "$RC"
stop_api
start_agent
sleep 4
if agent_alive; then ok "agent starts and stays up with the API down"; else bad "agent exited when started offline"; fi
eq "persisted config survived (version 3)" 3 "$(state_ver)"
start_api
eq "operator change -> 201" 201 "$(put 3 33)"
waitfor "agent catches up to version 4" 15 applied 4

# ---- 5. clean shutdown ---------------------------------------------------
echo; echo "--- 5. shutdown"
SECONDS=0
kill -TERM "$AGENT_PID" 2>/dev/null; wait "$AGENT_PID" 2>/dev/null; RC=$?
AGENT_PID=""
eq "agent exit status" 0 "$RC"

echo
if [ "$FAILS" -eq 0 ]; then
  echo "ALL CHECKS PASSED"
else
  echo "$FAILS CHECK(S) FAILED"
  echo "--- agent log tail"; tail -n 15 "$TMP/agent.log"
  echo "--- api log tail";   tail -n 5 "$TMP/api.log"
fi
exit "$FAILS"
