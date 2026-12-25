#!/usr/bin/env bash
set -euo pipefail
binary="$(cd "$(dirname "$1")" && pwd)/$(basename "$1")"
expected="${2:?missing expected version}"
clean="$(mktemp -d)"
trap 'rmdir "$clean"' EXIT
actual="$(cd "$clean" && unset VERSION && "$binary" --version)"
actual="$(printf '%s' "$actual" | tr -d '\r' | tail -n 1)"
if [[ "$actual" != "$expected" ]]; then
  printf 'version mismatch: expected %s, got %s\n' "$expected" "$actual" >&2
  exit 1
fi
