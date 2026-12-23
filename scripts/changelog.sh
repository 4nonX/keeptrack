#!/bin/sh
# Prints what CHANGELOG.md says about a version, and fails when it says nothing.
#
#   sh scripts/changelog.sh 1.8.0
set -eu
cd "$(dirname "$0")/.."

awk -v heading="## [$1]" '
  /^## / { on = index($0, heading) == 1; next }
  on { print; if (NF) found = 1 }
  END { exit !found }
' CHANGELOG.md || { echo "CHANGELOG.md has no changes listed for version $1" >&2; exit 1; }
