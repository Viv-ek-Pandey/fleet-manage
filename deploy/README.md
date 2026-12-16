# Fleet deployment

Run these commands from the repository root. Docker, k3s, and permission to
import images into k3s are required.

```sh
# Build api, agent, and UI, then import all images into k3s (default)
./deploy/scripts/build-and-import.sh

# Build all images without importing (OrbStack or Docker Desktop)
IMPORT=none ./deploy/scripts/build-and-import.sh

kubectl kustomize deploy/k8s
kubectl apply -k deploy/k8s
kubectl -n fleet rollout status deployment/api
kubectl -n fleet rollout status deployment/ui
kubectl -n fleet rollout status statefulset/agent
kubectl -n fleet wait --for=condition=complete job/seed --timeout=120s
```

The script defaults to `api agent ui`. Pass component names to select builds,
for example `./deploy/scripts/build-and-import.sh ui` or
`IMPORT=none ./deploy/scripts/build-and-import.sh api ui`.
Set `IMPORT=k3s` explicitly for k3s import, or `IMPORT=none` to only build.

The UI is available at the Traefik ingress address at `/`. The ingress keeps
`/api` routed directly to the API service and routes all other paths to the UI
service. To access the UI without the ingress, port-forward the UI service:

```sh
kubectl -n fleet port-forward service/ui 8081:8081
```

Then open `http://localhost:8081/`. The UI container's API upstream is
configured to use the in-cluster API service.

To re-run the idempotent seed Job:

```sh
kubectl -n fleet delete job seed --ignore-not-found
kubectl apply -k deploy/k8s
kubectl -n fleet wait --for=condition=complete job/seed --timeout=120s
```
