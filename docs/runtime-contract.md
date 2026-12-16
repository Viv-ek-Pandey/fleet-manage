# Runtime Contract

Everything the Dockerfiles, manifests and code must agree on. Change it here first.

## Cluster layout

| Item | Value |
|---|---|
| Namespace | `fleet` |
| Ingress | hostless rule: `/api` goes to Service `api:8080`, `/` goes to Service `ui:8081` (Traefik, no prefix stripping) |
| Agents reach the API via | `http://api.fleet.svc.cluster.local:8080` (Service, not Ingress) |
| Container user | UID/GID `65532`, non-root, `fsGroup: 65532` on pods with volumes |
| Image tags | `fleet/api:dev`, `fleet/ui:dev`, `fleet/agent:dev`, `imagePullPolicy: IfNotPresent` |

## Components

| Component | Kind | Port | Volume | Probes |
|---|---|---|---|---|
| API | Deployment, 1 replica, strategy `Recreate` | 8080 | PVC `api-data` mounted at `/data` | liveness `/healthz`, readiness `/readyz` |
| UI | Deployment | 8081 | none | liveness and readiness `GET /` |
| Agent | StatefulSet, 3 replicas | none (no server) | PVC template `state` mounted at `/var/lib/agent` | exec probe: state-dir writable. Process is the liveness signal |
| Seed | Job (idempotent) | n/a | none | n/a |

All containers have resource requests and limits. Start with 50m / 64Mi requests and 250m / 128Mi limits, then adjust.

## API environment

| Variable | Default | Meaning |
|---|---|---|
| `FLEET_HTTP_ADDR` | `:8080` | listen address |
| `FLEET_DB_PATH` | `/data/fleet.db` | SQLite file (WAL mode, `busy_timeout` set) |
| `FLEET_LOG_LEVEL` | `info` | `debug`, `info`, `warn`, `error` |
| `FLEET_SHUTDOWN_TIMEOUT` | `20s` | max time to drain on SIGTERM. Pod `terminationGracePeriodSeconds` is 30 |
| `FLEET_MAX_WAIT` | `30s` | cap for long-poll `wait` |

Logs: JSON via `log/slog` on stdout, one line per request with `request_id`, method, path, status, duration, author when present. Migrations are embedded SQL files, applied at startup inside a transaction, tracked in a `schema_migrations` table.

## Agent environment

| Variable | Default | Meaning |
|---|---|---|
| `FLEET_API_URL` | none (required) | API base URL, without `/api/v1` |
| `FLEET_DEVICE_ID` | none | explicit device ID. If unset, derive from the pod ordinal below |
| `FLEET_DEVICE_IDS` | none | comma-separated list, for example `cam-01,cam-02,sensor-01`. Index = pod ordinal |
| `FLEET_POD_NAME` | none | from the downward API (`metadata.name`), ordinal is the numeric suffix |
| `FLEET_STATE_DIR` | `/var/lib/agent` | holds `applied.json` |
| `FLEET_POLL_INTERVAL` | `30s` | gap between polls when wait is 0, plus about 10% jitter |
| `FLEET_WAIT` | `0` | long-poll seconds. `0` means plain polling (long poll is a stretch goal) |
| `FLEET_BACKOFF_BASE` | `1s` | first retry delay |
| `FLEET_BACKOFF_MAX` | `60s` | retry delay cap. Full jitter, reset on success |
| `FLEET_HTTP_TIMEOUT` | `10s` | per-request timeout (plus `FLEET_WAIT` when long polling) |
| `FLEET_LOG_LEVEL` | `info` | as above |

The agent does not receive a device type environment variable. The registered device type is authoritative and is returned by the API in the `X-Device-Type` response header on both 200 and 304 config responses. The agent selects its validator from this header and verifies it against persisted state.

### Agent state file

`$FLEET_STATE_DIR/applied.json`:

```json
{ "device_id": "cam-01", "device_type": "camera", "version": 7, "etag": "\"7\"", "applied_at": "...", "config": { "...": "..." } }
```

- Written as temp file in the same directory, `fsync`, atomic `rename`, then `fsync` the directory.
- On startup: load the file, verify its `device_id` matches the configured device ID, then **re-validate** it using its persisted `device_type`. If the ID differs (for example, a PVC was attached to the wrong pod after a reorder), log an identity-mismatch error and treat the file as missing. If the file is missing, the agent waits for the first successful fetch. If it is corrupt or invalid, log an error and treat it as missing.
- On every successful apply, log exactly one line: `applied device=cam-01 version=7`.
- If the server sends an invalid config: do not write it, log `rejected device=cam-01 version=8 reason=...`, keep the last good config, and remember the rejected ETag and device type in memory so it keeps getting 304s. Clear the rejected ETag after a successful fetch of a different version.
- Every config response, including 304, must include `X-Device-Type`. If the header is missing or does not match the persisted device type, reject the response and keep the last good config. Treat a type mismatch as an operational/configuration error: retry at the maximum backoff and log clearly. Recovery requires correcting the device registration/identity or wiping the affected device's state directory so it can bootstrap again; document this in the README.
- If the server returns a valid version lower than the locally applied version, the server is authoritative (for example, the database may have been reset). Log `warn version regressed device=cam-01 from=7 to=2`, then validate and apply the returned version normally.
- A 404 or any 5xx or network error is retried with backoff. 4xx other than 404 is logged and retried at the maximum delay.

## UI

| Item | Value |
|---|---|
| Server | tiny Go binary serving embedded static files on `:8081` (scratch or distroless image) |
| Local dev | `FLEET_API_UPSTREAM=http://localhost:8080` makes it proxy `/api` for same-origin behaviour |
| Pages | sites and devices list, device detail with a camera or sensor-specific config form, edit and save, history with diff, rollback dialog. Render the form based on the device `type`; place validation errors beside fields using the API error `field` path. Preserve edits after validation errors and conflicts. |
| Author | an "Author" field, stored in `localStorage` and sent as `X-User` |

## Seed data

Site `offshore-1` (timezone `Europe/Oslo`) with devices `cam-01` (camera), `cam-02` (camera), `sensor-01` (sensor). The seed Job creates them through the API and ignores `409 already_exists`.

## Repo layout

```
cmd/api/            main for the API
cmd/agent/          main for the agent
cmd/ui/             main for the static UI server
internal/domain/    config types and validation (shared by API and agent)
internal/api/       transport, service, repository, migrations
internal/agent/     poll loop, state store, backoff
ui/                 static HTML, JS, CSS (embedded by cmd/ui)
deploy/             Dockerfiles, kustomize base, scripts
docs/               contracts, DESIGN inputs, ai-transcripts/
```

## Commands (must work from a clean checkout)

| Command | What it does |
|---|---|
| `go test ./...` | all tests, no external services needed |
| `make run-api` / `make run-agent` / `make run-ui` | run locally |
| `./deploy/scripts/build-and-import.sh` | build the three images, `docker save`, `k3s ctr images import` |
| `kubectl apply -k deploy/k8s` | deploy everything |
