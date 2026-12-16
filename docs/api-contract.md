# API Contract (v1)

Source of truth for routes, payloads and status codes. If code and this file disagree, fix one of them in the same commit.

## 1. Conventions

- Base path: `/api/v1`. Health endpoints live at the root: `/healthz`, `/readyz`.
- JSON only. Request bodies are limited to 64 KiB. Unknown fields in request envelopes (the outer request object, such as an unexpected field beside `config` and `message`) are rejected with 400. Inside a `config` document, unknown fields, missing fields and wrong JSON types are configuration validation failures (422) with field-level `errors[]`.
- Timestamps are RFC 3339 UTC, for example `2026-12-16T09:30:00Z`.
- IDs (`site.id`, `device.id`) are client-supplied slugs matching `^[a-z0-9][a-z0-9-]{0,62}$`. They are never reused, even after a delete. Device IDs are globally unique, not per site.
- **Every write** (POST, PUT, DELETE) requires `X-User: <1-64 printable chars>`. Missing or invalid gives 400. Reads do not need it.
- `X-Request-ID` is accepted and echoed. The server generates one if absent.
- ETag format for config is the version number as a strong ETag: `"7"`.

## 2. Error format

Content type `application/problem+json`.

```json
{
  "type": "about:blank",
  "title": "Validation failed",
  "status": 422,
  "code": "validation_failed",
  "detail": "2 fields are invalid",
  "request_id": "b3c1...",
  "errors": [
    { "field": "capture_interval_s", "message": "must be between 5 and 3600" },
    { "field": "night_mode.start", "message": "must be HH:MM (24h)" }
  ]
}
```

- `field` is a dotted path into the config document (`night_mode.start`). For site and device bodies it is the JSON field name.
- `code` is a stable machine-readable string. The UI switches on `code`, never on `title` or `detail`.
- A 409 caused by a stale write additionally carries `current` (a full Version object, section 5), so the UI can show what changed without a second request.

### Status code table

| Status | `code` | When |
|---|---|---|
| 400 | `bad_request` | Malformed JSON, unknown request-envelope field, bad query parameter, malformed `If-Match`, missing or invalid `X-User` |
| 404 | `not_found` | Site, device or version does not exist (soft-deleted devices count as not found) |
| 409 | `version_conflict` | `If-Match` does not equal the current version. Body includes `current` |
| 409 | `already_exists` | Create with an ID that is or was used |
| 409 | `site_not_empty` | Delete a site that still has active devices |
| 422 | `validation_failed` | Well-formed request with invalid site/device fields or invalid config content, including unknown/missing config fields and wrong JSON types. Body includes `errors[]` |
| 428 | `precondition_required` | Config write or rollback without `If-Match` |
| 500 | `internal` | Unexpected. Details only in logs, never in the response |
| 503 | `unavailable` | Only from `/readyz` (and while draining on SIGTERM) |
|405 |method_not_allowed |

## 3. Config documents and validation

A device's immutable `type` determines the shape of its configuration document. Camera and sensor configurations are deliberately separate: camera fields do not appear in sensor documents, and sensor fields do not appear in camera documents. Both are stored as canonical JSON in the version record and share the same versioning, history and rollback behaviour.

All fields in the selected type's document are required. Unknown fields, missing fields and wrong JSON types inside `config` are validation failures (422), with field-level errors. Unknown fields in the outer request envelope remain malformed requests (400).

Validation is implemented as pure functions in `internal/domain`, shared by the API and agent through one entry point, for example:

```go
func ParseAndValidate(deviceType string, raw json.RawMessage) (json.RawMessage, []FieldError)
```

The API selects the validator using the device type stored in the database; it never trusts a type supplied alongside a config update. The agent selects the validator using the `X-Device-Type` response header and verifies it against its persisted device type.

### Camera configuration

```json
{
  "capture_interval_s": 30,
  "light_mode": "auto",
  "upload_bandwidth_kbps": 512,
  "night_mode": { "enabled": true, "start": "22:00", "end": "05:00" }
}
```

| Field | Rule |
|---|---|
| `capture_interval_s` | integer, 5 to 3600 |
| `light_mode` | one of `on`, `off`, `auto` |
| `upload_bandwidth_kbps` | integer, 1 to 100000 |
| `night_mode.enabled` | boolean |
| `night_mode.start`, `night_mode.end` | `HH:MM`, 24-hour, zero padded; always validated even when `enabled` is false |
| `night_mode` (cross-field) | when `enabled` is true, `start` must not equal `end`. `start` later than `end` is valid and means the window spans midnight |

### Sensor configuration

```json
{
  "sampling_interval_s": 10,
  "temperature_threshold_c": 45.5,
  "humidity_threshold_pct": 80
}
```

| Field | Rule |
|---|---|
| `sampling_interval_s` | integer, 5 to 3600 |
| `temperature_threshold_c` | number, -40 to 125 inclusive |
| `humidity_threshold_pct` | number, 0 to 100 inclusive |

The sensor fields and ranges are implementation assumptions because the assignment does not prescribe a sensor schema. Record the assumption in `DESIGN.md`.

Times in camera `night_mode` are interpreted in the owning site's timezone.

**Canonical form:** the server parses the selected type into its typed struct and re-serializes with fixed field order. That canonical JSON is what gets stored, compared (for no-op detection) and returned. The agent uses the same domain types and validation rules.

**Default configurations:** when a device is created without `config`, the API uses the default for its type:
- `camera`: the camera example above.
- `sensor`: the sensor example above.

A config supplied during device creation must match the selected device type and pass that type's validation.

## 4. Sites

```
POST   /api/v1/sites            body {id, name, timezone}          -> 201 Site, Location header
GET    /api/v1/sites                                               -> 200 {items: [Site]}
GET    /api/v1/sites/{id}                                          -> 200 Site
PUT    /api/v1/sites/{id}       body {name, timezone}              -> 200 Site   (id is immutable)
DELETE /api/v1/sites/{id}                                          -> 204        (409 site_not_empty)
```

```json
{ "id": "offshore-1", "name": "Offshore Platform 1", "timezone": "Europe/Oslo",
  "created_at": "...", "updated_at": "...", "updated_by": "alice" }
```

Rules: `name` 1 to 100 chars. `timezone` must be a valid IANA name (`time.LoadLocation` succeeds). Site and device metadata updates are last-write-wins. Only configuration needs optimistic concurrency.

## 5. Devices

```
POST   /api/v1/sites/{site_id}/devices   body {id, name, type, config?}  -> 201 DeviceWithConfig
GET    /api/v1/sites/{site_id}/devices                                   -> 200 {items: [Device]}
GET    /api/v1/devices/{id}                                              -> 200 DeviceWithConfig
PUT    /api/v1/devices/{id}              body {name}                     -> 200 Device
DELETE /api/v1/devices/{id}                                              -> 204 (soft delete)
```

```json
// Device
{ "id": "cam-01", "site_id": "offshore-1", "name": "Bow camera", "type": "camera",
  "current_version": 7, "created_at": "...", "updated_at": "...", "updated_by": "alice" }

// DeviceWithConfig = Device + { "current": <Version> }
```

Rules:

- `type` is one of `camera`, `sensor`. It is immutable after creation. `name` is 1 to 100 chars.
- Creating a device **atomically creates version 1** from `config` (validated) or the default config. The author is `X-User`, the message is `"Initial version"`.
- Soft delete: history is kept, the device disappears from lists and its config endpoint returns 404. The ID cannot be reused.

## 6. Config and versions

### Version object

```json
{
  "device_id": "cam-01",
  "version": 7,
  "config": { "...": "..." },
  "author": "alice",
  "message": "Lower bandwidth for storm week",
  "created_at": "...",
  "restored_from": null
}
```

`restored_from` is the source version number when created by a rollback, otherwise `null`. `message` is `""` when not given (max 500 chars).

### Read current config (this is also the agent read path)

```
GET /api/v1/devices/{id}/config[?wait=<seconds>]
Headers: If-None-Match: "7"   (optional)
```

- 200 with a Version object and headers `ETag: "7"` and `X-Device-Type: camera|sensor`.
- 304 with no body when `If-None-Match` equals the current ETag. Always include both `ETag` and `X-Device-Type` headers on 304, so the agent can identify the registered type even when the config is unchanged.
- Always send `Cache-Control: no-cache` (clients must revalidate, which is cheap).
- **Long poll (stretch goal):** with `wait` between 1 and 30, if `If-None-Match` equals the current version the server holds the request until the version changes (then 200) or `wait` expires (then 304). `wait` absent or 0 gives plain polling. `wait` above 30 is clamped to 30. Held requests must be released on SIGTERM.

### Update config

```
PUT /api/v1/devices/{id}/config
Headers: If-Match: "7"      (required), X-User (required)
Body:    { "config": {...}, "message": "optional" }
```

| Outcome | Response |
|---|---|
| Based on current version, content differs | 201, new Version, `ETag: "8"`, `Location: /api/v1/devices/{id}/versions/8` |
| Based on current version, content identical to current (after canonicalization) | 200, current Version unchanged, **no new version** |
| `If-Match` missing | 428 `precondition_required` |
| `If-Match` malformed | 400 |
| `If-Match` is not the current version | 409 `version_conflict` with `current` |
| Config invalid | 422 `validation_failed` with `errors[]` |

Check order: validate `X-User`; parse the request envelope (unknown envelope fields are 400); require and parse `If-Match` (missing is 428, malformed is 400); look up the active device (404, and obtain its registered type); validate `config` against that type (422); then perform the transactional version check and insert (409 on stale version). The version check and insert happen in one transaction, and the `(device_id, version)` unique constraint is the backstop. A unique violation maps to 409 as well.

### History

```
GET /api/v1/devices/{id}/versions?limit=20&before=<version>
  -> 200 { "items": [Version, ...newest first], "next_before": 3 | null }
GET /api/v1/devices/{id}/versions/{n}  -> 200 Version
```

- `limit` defaults to 20, max 100. `before` is exclusive. Omitting it starts at the newest.
- `next_before` is the lowest version in the page when more remain, otherwise `null`. Pass it as `before` to get the next page.

### Rollback

```
POST /api/v1/devices/{id}/rollback
Headers: If-Match: "7" (required), X-User (required)
Body:    { "to_version": 3, "message": "optional" }
```

- Copies version 3's config into a **new** version (8) with `restored_from: 3`. Default message is `"Rollback to v3"`.
- Responses are the same as config update: 201 new Version, 200 if content equals current (no-op), 428, 409, 400.
- Check order: validate `X-User`; parse the rollback envelope (unknown envelope fields are 400); require and parse `If-Match`; look up the active device (404, obtaining its registered type); look up `to_version` (404 if absent); validate the source config against the device's current type (422 if it no longer validates); then perform the transactional version check and insert (409 if stale).
- History is append-only. Nothing is ever updated or deleted.

## 7. Optional: audit trail (stretch)

```
GET /api/v1/audit?device_id=&site_id=&author=&before=<created_at|id cursor>&limit=
  -> 200 { "items": [Version + site_id], "next_before": "..." | null }
```

Read-only view over configuration versions, newest first across all devices.

## 8. Operational endpoints

- `GET /healthz` returns 200 `{"status":"ok"}` while the process is alive. No dependencies checked.
- `GET /readyz` returns 200 if a DB ping succeeds and the server is not draining, otherwise 503. After SIGTERM it returns 503 immediately.
