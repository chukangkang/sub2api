#!/usr/bin/env bash
set -uo pipefail
GW=http://127.0.0.1:8080
echo "=== /health ==="
curl -s -o /dev/null -w '%{http_code}\n' $GW/health

echo "=== /v1/messages (with dummy key to pass apiKeyAuth) ==="
curl -s -w '\nHTTP %{http_code}\n' -X POST $GW/v1/messages \
  -H 'content-type: application/json' -H 'anthropic-version: 2023-06-01' \
  -H 'x-api-key: sk-test-dummy' \
  -d '{"model":"claude-sonnet-4-5","max_tokens":16,"messages":[{"role":"user","content":"hi"}]}' | head -c 800
echo

echo "=== license status header check ==="
curl -s -D - -o /dev/null -X POST $GW/v1/messages \
  -H 'content-type: application/json' -H 'anthropic-version: 2023-06-01' \
  -H 'x-api-key: sk-test-dummy' \
  -d '{"model":"claude-sonnet-4-5","max_tokens":16,"messages":[{"role":"user","content":"hi"}]}' 2>&1 | grep -i 'x-sub2api-license-status\|HTTP/'

echo "=== recent license log ==="
docker logs sub2api --since 5m 2>&1 | grep -i 'license' | tail -n 5