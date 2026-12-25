#!/usr/bin/env bash
set -euo pipefail
image="${1:?missing image}"
expected="${2:?missing version}"
actual=$(docker run --rm "$image" --version | tr -d '\r' | tail -n 1)
[[ "$actual" == "$expected" ]] || { echo "expected $expected, got $actual" >&2; exit 1; }

# No published ports or external network. Exercise the image's real entrypoint.
id=$(docker run -d --network none "$image")
trap 'docker rm -f "$id" >/dev/null' EXIT
python=python3
python3 -V >/dev/null 2>&1 || python=python
for _ in {1..60}; do
  if docker exec "$id" wget -qO- -T 2 http://127.0.0.1:3000/api/status |
    "$python" -c 'import json,sys; s=json.load(sys.stdin); sys.exit(not (s["success"] and s["data"]["version"] == sys.argv[1]))' "$expected" 2>/dev/null; then
    docker stop -t 30 "$id" >/dev/null
    [[ "$(docker inspect --format '{{.State.ExitCode}}' "$id")" == 0 ]]
    exit 0
  fi
  sleep 1
done
docker logs --tail 40 "$id"
exit 1
