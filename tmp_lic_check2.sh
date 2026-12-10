#!/usr/bin/env bash
set -uo pipefail
echo "=== gateway config.yaml license section ==="
docker exec sub2api sh -c "sed -n '/^license:/,/^[a-z]/p' /app/data/config.yaml 2>/dev/null || cat /app/data/config.yaml 2>/dev/null | sed -n '/license/,+8p'"

echo "=== gateway computed machine code (runtime) ==="
docker exec sub2api /app/sub2api -machine-code 2>&1 | tail -1

echo "=== gateway env (all LICENSE / DMI / HOSTNAME-ish) ==="
docker inspect sub2api --format '{{range .Config.Env}}{{println .}}{{end}}' | grep -Ei 'LICENSE|DMI|HOSTNAME' || echo "(none)"

echo "=== gateway container hostname ==="
docker exec sub2api sh -c 'hostname'