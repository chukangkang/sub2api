#!/usr/bin/env bash
echo "=== compose file: hostname / machine-id / DMI lines ==="
grep -nE 'hostname|machine-id|SUB2API_DMI|container_name' /root/sub2api/deploy/docker-compose.yml 2>/dev/null || echo "(file not found or no match)"
echo "=== git log (top 3) ==="
cd /root/sub2api && git log --oneline -3 2>/dev/null || echo "(not a git repo)"