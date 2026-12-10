#!/usr/bin/env bash
echo "=== container created/started ==="
docker inspect sub2api --format 'created={{.Created}} started={{.State.StartedAt}}'
echo "=== hostname (inside container) ==="
docker exec sub2api cat /proc/sys/kernel/hostname
echo "=== /etc/machine-id (inside container) ==="
docker exec sub2api sh -c 'if [ -f /etc/machine-id ]; then cat /etc/machine-id; else echo MISSING; fi'
echo "=== /var/lib/dbus/machine-id (inside container) ==="
docker exec sub2api sh -c 'if [ -f /var/lib/dbus/machine-id ]; then cat /var/lib/dbus/machine-id; else echo MISSING; fi'
echo "=== SUB2API_DMI_PRODUCT_UUID env ==="
docker inspect sub2api --format '{{range .Config.Env}}{{println .}}{{end}}' | grep -E '^SUB2API_DMI_PRODUCT_UUID=' || echo "(unset)"
echo "=== host /etc/machine-id ==="
cat /etc/machine-id 2>/dev/null || echo MISSING
echo "=== host /sys dmi product_uuid ==="
cat /sys/class/dmi/id/product_uuid 2>/dev/null || echo MISSING
echo "=== compose file in use (find) ==="
docker inspect sub2api --format '{{index .Config.Labels "com.docker.compose.project.working_dir"}}'