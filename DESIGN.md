# Design decisions

## Device-type-specific configuration documents

Camera and sensor configurations use separate, non-overlapping JSON schemas. The device's type is immutable after creation and is stored in the management database. The API selects the validator from this registered type; agents learn the type from the `X-Device-Type` response header and verify it against their persisted state.

**Why this approach**
- A camera-only field cannot accidentally be accepted as a sensor setting, or vice versa.
- Validation errors can identify precise fields and wrong types.
- An immutable device type makes validator selection unambiguous.
- A single version-history mechanism still serves all device types; configuration is stored as canonical JSON in each version record.

**Trade-offs**
- Every config write must load the device record before validation so the API knows which schema applies.
- The UI must render a form appropriate to the device type.
- Adding a new device type requires a new typed config, validator, default document, tests and UI form.

## Sensor schema assumption

The assignment does not prescribe a sensor configuration schema. This implementation assumes:
- `sampling_interval_s`: integer from 5 through 3600.
- `temperature_threshold_c`: number from -40 through 125 inclusive.
- `humidity_threshold_pct`: number from 0 through 100 inclusive.

These values are illustrative domain rules for the assignment, not requirements supplied by the brief.

## Agent identity and recovery

The API's registered device type is authoritative. Agents identify themselves by device ID and do not accept a device type override from environment variables. The agent persists device ID and type with its last applied configuration. A mismatched persisted device ID is treated as stale/wrong local state and is not loaded. A type mismatch is treated as an operational error; the agent preserves the last known-good config and retries at maximum backoff until the registration/identity is corrected or the affected state directory is reset.

The server is authoritative for configuration version. If a valid server response has a lower version than the locally persisted version (for example after a local database reset), the agent logs a warning and applies the valid server version.

## HTTP error classification

Unknown fields in request envelopes are malformed requests (400). Unknown, missing or wrongly typed fields inside a device-type-specific `config` document are semantic validation failures (422), with field-level paths so the UI can retain the user's input and identify the problem.

