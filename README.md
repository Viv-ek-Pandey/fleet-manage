# Fleet Config Service

Fleet Config Service manages versioned configuration for registered camera and
sensor devices. It includes a Go management API, an operator UI, and a device
agent that polls for configuration and retains its last valid configuration
when the API is unavailable. The API stores data in SQLite.

## Requirements

- Go 1.22 or newer
- For Kubernetes deployment: Docker, `kubectl`, a Kubernetes cluster with
  Traefik Ingress, and permission to import images into k3s when using the
  default image script mode

## Run locally

From the repository root, prepare writable local paths:

```sh
mkdir -p data/agent
```

Start each component in a separate terminal.

### 1. Start the API

```sh
FLEET_DB_PATH=./data/fleet.db make run-api
```

The API listens on `http://localhost:8080`. Its default database path is
`/data/fleet.db`; the command above overrides that path for local development.

### 2. Seed demo data

After the API is ready, run:

```sh
FLEET_API_URL=http://localhost:8080 go run ./cmd/seed
```

This creates the demo site `offshore-1` and devices `cam-01`, `cam-02`, and
`sensor-01`. The seed operation is safe to rerun; existing records are left
alone.

### 3. Start the operator UI

```sh
FLEET_API_UPSTREAM=http://localhost:8080 make run-ui
```

Open [http://localhost:8081](http://localhost:8081). The UI stores the author
name in browser `localStorage` and sends it with write requests.

### 4. Optionally start a device agent

After seeding the demo data, run an agent for one device:

```sh
FLEET_API_URL=http://localhost:8080 \
FLEET_DEVICE_ID=cam-01 \
FLEET_STATE_DIR=./data/agent \
make run-agent
```

The agent polls the API and persists its applied configuration under
`./data/agent`. Stop it with Ctrl+C.

## Build and test

```sh
go test ./...
go vet ./...
make build
```

`make build` builds the API, agent, and UI binaries into `bin/`. The frontend
uses plain HTML, CSS, and JavaScript modules; there is no frontend build step.

## Deploy to Kubernetes

The Kustomize resources deploy into the `fleet` namespace. The setup includes
the API, UI, three device agents, persistent storage for the API and agents,
an idempotent seed Job, and a Traefik Ingress.

Build and import the three development images into k3s:

```sh
./deploy/scripts/build-and-import.sh
```

To build without importing, for example when using Docker Desktop or OrbStack:

```sh
IMPORT=none ./deploy/scripts/build-and-import.sh
```

Apply and verify the deployment:

```sh
kubectl kustomize deploy/k8s
kubectl apply -k deploy/k8s
kubectl -n fleet rollout status deployment/api
kubectl -n fleet rollout status deployment/ui
kubectl -n fleet rollout status statefulset/agent
kubectl -n fleet wait --for=condition=complete job/seed --timeout=120s
```

The seed Job is configured to expire after completion, so the final wait
command can be skipped if the Job has already been removed.

The Ingress routes `/api` to the API Service and other paths (including `/`)
to the UI Service. Open `http://<ingress-address>/` using the address provided
by the cluster's Traefik Ingress. For access without Ingress, use:

```sh
kubectl -n fleet port-forward service/ui 8081:8081
```

Then open [http://localhost:8081](http://localhost:8081).

For component-specific image builds, configuration, troubleshooting, and
seed-job instructions, see [deploy/README.md](./deploy/README.md).
