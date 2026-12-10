#!/usr/bin/env bash
docker logs sub2api --since 10m 2>&1 | grep -i 'license' | awk '{a[NR]=$0} END{n=NR; s=(n>6?n-6:1); for(i=s;i<=n;i++) print a[i]}'