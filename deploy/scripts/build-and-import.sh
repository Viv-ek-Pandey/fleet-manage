#!/usr/bin/env bash
set -euo pipefail

import_mode="${IMPORT:-k3s}"
case "$import_mode" in
    k3s|none) ;;
    *)
        printf 'Unsupported IMPORT value: %s (use k3s or none)\n' "$import_mode" >&2
        exit 2
        ;;
esac

if (($# == 0)); then
    components=(api agent ui)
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
        agent)
            docker build --file deploy/docker/agent.Dockerfile --tag fleet/agent:dev .
            images+=(fleet/agent:dev)
            ;;
        ui)
            docker build --file deploy/docker/ui.Dockerfile --tag fleet/ui:dev .
            images+=(fleet/ui:dev)
            ;;
        *)
            printf 'Unsupported component: %s (currently available: api, agent, ui)\n' "$component" >&2
            exit 2
            ;;
    esac
done

printf 'Built images: %s\n' "${images[*]}"
if [[ "$import_mode" == "k3s" ]]; then
    printf 'Importing images into k3s: %s\n' "${images[*]}"
    docker save "${images[@]}" | sudo k3s ctr images import -
    printf 'Imported into k3s: %s\n' "${images[*]}"
else
    printf 'Skipping k3s import (IMPORT=none); Docker and OrbStack/Docker Desktop share the local image store\n'
fi
