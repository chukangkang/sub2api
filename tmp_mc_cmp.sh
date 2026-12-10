#!/usr/bin/env bash
echo "=== issued license(s): key + machine_code ==="
TOKEN="$(docker inspect sub2api-licenseserver --format '{{range .Config.Env}}{{println .}}{{end}}' | grep -E '^LICENSE_ADMIN_TOKEN=' | head -1 | cut -d= -f2-)"
curl -s http://127.0.0.1:8090/api/v1/admin/licenses -H "Authorization: Bearer $TOKEN"
echo
echo "=== gateway runtime machine code ==="
docker exec sub2api /app/sub2api -machine-code 2>&1 | awk 'END{print}'
echo "=== gateway LICENSE_KEY (current) ==="
docker inspect sub2api --format '{{range .Config.Env}}{{println .}}{{end}}' | grep -E '^LICENSE_KEY='