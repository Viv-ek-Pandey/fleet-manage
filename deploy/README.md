# Fleet deployment

Run these commands from the repository root. Docker, k3s, and permission to
import images into k3s are required.

```sh
# Build api and agent, then import both into k3s (default)
./deploy/scripts/build-and-import.sh

# Build only without importing (OrbStack or Docker Desktop)
IMPORT=none ./deploy/scripts/build-and-import.sh api agent

kubectl kustomize deploy/k8s
kubectl apply -k deploy/k8s
kubectl -n fleet rollout status deployment/api
kubectl -n fleet rollout status statefulset/agent
kubectl -n fleet wait --for=condition=complete job/seed --timeout=120s
```

The script defaults to `api agent`. Pass component names to select builds,
for example `./deploy/scripts/build-and-import.sh agent`.
Set `IMPORT=k3s` explicitly for k3s import, or `IMPORT=none` to only build.

To re-run the idempotent seed Job:

```sh
kubectl -n fleet delete job seed --ignore-not-found
kubectl apply -k deploy/k8s
kubectl -n fleet wait --for=condition=complete job/seed --timeout=120s
```
