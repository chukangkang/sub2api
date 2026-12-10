#!/usr/bin/env bash
set -uo pipefail
echo "=== health ==="
curl -s -o /dev/null -w '%{http_code}\n' http://127.0.0.1:8090/health

echo "=== admin token (from container env) ==="
TOKEN="$(docker inspect sub2api-licenseserver --format '{{range .Config.Env}}{{println .}}{{end}}' | grep -E '^LICENSE_ADMIN_TOKEN=' | head -1 | cut -d= -f2-)"
echo "token_len=${#TOKEN}"

echo "=== licenses list ==="
curl -s http://127.0.0.1:8090/api/v1/admin/licenses -H "Authorization: Bearer $TOKEN"
echo

echo "=== gateway LICENSE_KEY (from sub2api container env) ==="
docker inspect sub2api --format '{{range .Config.Env}}{{println .}}{{end}}' | grep -E '^LICENSE_(KEY|SERVER_URL)='