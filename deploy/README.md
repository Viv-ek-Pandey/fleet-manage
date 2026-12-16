# API deployment

Run these commands from the repository root. Docker, k3s, and permission to
import images into k3s are required.

```sh
./deploy/scripts/build-and-import.sh
kubectl kustomize deploy/k8s
kubectl apply -k deploy/k8s
kubectl -n fleet rollout status deployment/api
```

The script defaults to the API image; pass component names to select builds,
for example `./deploy/scripts/build-and-import.sh api`.
