#!/bin/sh
# Builds the files of a GitHub release into the folder "release".
# The web app has to be built already.
#
#   sh scripts/build-release.sh 1.8.0
set -eu
cd "$(dirname "$0")/.."
version=$1
test -f internal/webui/dist/index.html || { echo "Run \"make web\" first." >&2; exit 1; }

rm -rf release
mkdir release
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

for arch in amd64 arm64; do
  CGO_ENABLED=0 GOOS=linux GOARCH=$arch go build -trimpath -ldflags "-s -w -X main.version=$version" -o "$work/keeptrack" ./cmd/keeptrack
  tar -czf "release/keeptrack-$version-linux-$arch.tar.gz" -C "$work" keeptrack
done

# The same two shapes that the server offers, see extension/extension.go.
mkdir "$work/keeptrack-extension"
cp -r extension/*.js extension/*.html extension/*.css extension/*.json extension/icons "$work/keeptrack-extension/"
out=$PWD/release
(cd "$work" && zip -qrX "$out/keeptrack-extension-$version.zip" keeptrack-extension)
(cd "$work/keeptrack-extension" && zip -qrX "$out/keeptrack-extension-$version.xpi" .)

(cd release && sha256sum -- * > "$work/sums" && mv "$work/sums" sha256sums.txt)
ls -l release
