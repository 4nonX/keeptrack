#!/bin/sh
# Prints the version, and fails when the files disagree about it.
#
#   sh scripts/check-version.sh          the files have to agree with each other
#   sh scripts/check-version.sh 1.8.0    and with this version
set -eu
cd "$(dirname "$0")/.."

json_version() { sed -n 's/^  "version": "\(.*\)",$/\1/p' "$1" | head -n 1; }

want=${1:-$(json_version frontend/package.json)}
status=0
check() {
  if [ "$2" != "$want" ]; then
    echo "$1 has version \"$2\" instead of \"$want\"" >&2
    status=1
  fi
}
check frontend/package.json "$(json_version frontend/package.json)"
check frontend/package-lock.json "$(json_version frontend/package-lock.json)"
check extension/manifest.json "$(json_version extension/manifest.json)"
check Dockerfile "$(sed -n 's/^ARG VERSION=//p' Dockerfile)"
check docker-compose.yml "$(sed -n 's/^    image: .*keeptrack:\([0-9.]*\)}*$/\1/p' docker-compose.yml)"
check .env.example "$(sed -n 's/^# .*keeptrack:\([0-9.]*\)$/\1/p' .env.example)"
[ "$status" -eq 0 ] && echo "$want"
exit "$status"
