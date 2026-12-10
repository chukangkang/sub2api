#!/usr/bin/env bash
set -uo pipefail
GW=http://127.0.0.1:8080
echo "=== /health ==="
curl -s -o /dev/null -w '%{http_code}\n' $GW/health
echo "=== /v1/messages (Anthropic API, no key) ==="
curl -s -w '\nHTTP %{http_code}\n' -X POST $GW/v1/messages \
  -H 'content-type: application/json' -H 'anthropic-version: 2023-06-01' \
  -d '{"model":"claude-sonnet-4-5","max_tokens":16,"messages":[{"role":"user","content":"hi"}]}' | head -c 600
echo
echo "=== /api/v1/models (management API, no key) ==="
curl -s -w '\nHTTP %{http_code}\n' $GW/api/v1/models | head -c 400
echo
echo "=== recent license log lines ==="
docker logs sub2api --since 10m 2>&1 | grep -Ei 'license' | tail -5