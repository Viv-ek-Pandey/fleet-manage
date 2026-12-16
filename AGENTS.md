# AGENTS.md

Instructions for AI coding assistants working in this repo. Read this file, then the docs it points to, before changing anything.

## Project

Fleet Config Service: a Go API that stores versioned device configuration, a plain HTML/JS operator UI, and a Go device agent that polls config and survives outages. Everything deploys to a single-node k3s cluster in namespace `fleet`.

Priorities, in order: correctness, reliability when the network is bad, easy to run from a clean machine, readable code. A small correct system beats a large fragile one.

## Source of truth

- `docs/api-contract.md`: routes, payloads, status codes, error shape. Do not invent or rename anything.
- `docs/runtime-contract.md`: ports, env vars, file paths, probes, repo layout.
- `DESIGN.md`: decisions and the reasons. If you must deviate, stop and say so. Do not silently diverge.

## Hard rules

1. **Append-only history.** Version rows are never updated or deleted. Rollback inserts a new version.
2. **No lost updates.** Config writes and rollbacks require `If-Match`. The version check and the insert happen in one transaction. A stale base returns 409 with the `current` version in the body.
3. **One validation entry point.** Config validation lives in `internal/domain` only and is pure (no I/O). Expose one entry point, for example `ParseAndValidate(deviceType string, raw json.RawMessage) (canonical json.RawMessage, fields []FieldError)`. It dispatches to separate, non-overlapping camera and sensor schemas. The API selects `deviceType` from the registered device record; the agent selects it from the `X-Device-Type` response header and checks it against persisted state. API and agent both call this same entry point. Never duplicate rules.
4. **Agent never loses or corrupts its config.** Atomic write (temp file, fsync, rename). Never apply a config that fails validation. Backoff with jitter, never a hot loop, never exit because the API is down.
5. **Every write records an author** from `X-User`.
6. **No secrets in code or images.** Local defaults must be clearly marked.
7. **Errors:** map domain errors to status codes in the transport layer only. Never leak internal error text in responses. Log it with the request ID instead.

## Code conventions

- Go 1.22 or newer. Standard library first (`net/http` with the 1.22 mux, `log/slog`, `database/sql`). Add a dependency only when it clearly earns its place, and justify it in the commit message.
- SQLite via a pure-Go driver (`modernc.org/sqlite`) so builds need no CGO and images stay `scratch` or distroless.
- Layering inside `internal/api`: transport depends on service, service depends on a repository **interface**, SQLite implements it. Domain depends on nothing.
- Pass `context.Context` as the first parameter of anything that does I/O. Respect cancellation.
- Wrap errors with `%w`. Use sentinel or typed errors for conditions the transport layer maps (`ErrNotFound`, `ErrConflict`, `ValidationError`).
- No globals, no `init()` side effects. Inject dependencies in `main`.
- Config comes from environment variables only (see runtime contract). Fail fast at startup on invalid config.
- Table-driven tests. Keep tests deterministic: inject clocks and random sources instead of calling `time.Now` or `rand` directly in logic.
- Comments explain why, not what.

## Testing requirements

- `go test ./...` must pass with no network, Docker or external services.
- `internal/domain`: exhaustive table tests for every validation rule. Camera tests include interval boundaries (5 and 3600), invalid values just outside the range, integer-vs-fractional values, enum values, required/unknown fields, `HH:MM` boundaries, and midnight-spanning windows. Sensor tests include temperature boundaries (-40 and 125) and just-outside values, humidity boundaries (0 and 100) and just-outside values, sampling interval boundaries (5 and 3600), required/unknown fields, and wrong JSON types. Test a camera document sent to a sensor device and vice versa; both must return 422 with field-level errors.
- At least one integration test that starts the real HTTP handler on a temp SQLite file and covers: create device, update, stale write returns 409, rollback creates a new version, 304 on matching `If-None-Match`.
- Agent: tests for backoff bounds, atomic state store (including corrupt file), start-offline-from-disk, rejecting invalid server config, rejecting an `X-Device-Type` mismatch, and verifying that a 304 response carries and is checked against `X-Device-Type`. Test persisted device-ID mismatch, version regression (warn and accept a valid server-authoritative version), and type-mismatch recovery behaviour. Use `httptest` servers that fail on demand.

## Working agreement

- **One bounded task per session**, as given in the prompt. Do not build ahead of the task.
- Before coding, restate the task and list any assumption you are making that is not in the docs.
- If the docs are ambiguous or contradictory, ask. Do not guess silently.
- Keep the diff small and focused. No drive-by refactors or unrelated formatting changes.
- Finish by running `gofmt`, `go vet ./...` and `go test ./...`, and report the results.
- Summarize what you changed and anything you left undone or are unsure about, so the human can review it.

## Do not

- Do not add authentication, a new framework, an ORM or generated code unless asked.
- Do not weaken a test to make it pass.
- Do not change a contract file as part of a feature task. Propose the change and wait.
- Do not commit. The human reviews the diff and commits with their own message.
