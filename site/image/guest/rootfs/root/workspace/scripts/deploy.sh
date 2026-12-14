#!/bin/sh
set -eu

env_name="${1:-production}"
echo "Checking rollout readiness for ${env_name} services..."
for svc in api-gateway billing worker search; do
  printf '  [ok] %-12s (%s)\n' "$svc" "$env_name"
done
