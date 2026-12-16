#!/usr/bin/env bash
set -euo pipefail

if (($# == 0)); then
    components=(api)
else
    components=("$@")
fi

images=()
for component in "${components[@]}"; do
    case "$component" in
        api)
            docker build --file deploy/docker/api.Dockerfile --tag fleet/api:dev .
            images+=(fleet/api:dev)
            ;;
        *)
            printf 'Unsupported component: %s (currently available: api)\n' "$component" >&2
            exit 2
            ;;
    esac
done

printf 'Importing images into k3s: %s\n' "${images[*]}"
docker save "${images[@]}" | sudo k3s ctr images import -
printf 'Built and imported: %s\n' "${images[*]}"
