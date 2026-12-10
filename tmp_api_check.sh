#!/usr/bin/env bash
GW=http://127.0.0.1:8080
echo "=== /health ==="
curl -s -o /dev/null -w '%{http_code}\n' $GW/health
echo "=== /v1/messages (dummy key) ==="
curl -s -w '\nHTTP %{http_code}\n' -X POST $GW/v1/messages \
  -H 'content-type: application/json' -H 'anthropic-version: 2023-06-01' \
  -H 'x-api-key: sk-test' \
  -d '{"model":"claude-sonnet-4-5","max_tokens":16,"messages":[{"role":"user","content":"hi"}]}' | head -c 500
echo
echo "=== license log (last 3) ==="
docker logs sub2api --since 5m 2>&1 | grep -i 'license' | awk '{a[NR]=$0} END{n=NR;s=(n>3?n-3:1);for(i=s;i<=n;i++) print a[i]}'