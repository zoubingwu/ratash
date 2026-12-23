#!/usr/bin/env bash
# Assemble only the desktop payloads from the four verified packages.
set -euo pipefail
cd "$(dirname "$0")/.."
work=$(mktemp -d)
trap 'rm -rf -- "$work"' EXIT

# MyGo has no archive command for prebuilt, notarized inputs. Compile its
# private codecs in an isolated build directory, pinned by mygo/go.sum.
sdk=$(cd mygo && go mod download github.com/egoist/mygo && go list -mod=readonly -m -f '{{.Dir}}' github.com/egoist/mygo)
mkdir -p "$work/internal/update"
cp mygo/go.mod mygo/go.sum "$work/"
cp -R mygo/internal/manifest "$work/internal/"
cp "$sdk/internal/update/"*.go "$work/internal/update/"
cp scripts/desktop-feed.go "$work/main.go"
(cd "$work" && GOWORK=off go build -mod=readonly -o feed main.go)
if [[ ${1:-} == --check ]]; then
    exit 0
fi

dist=$1
mac=$2
previous=$3
version=$(cat VERSION)
inputs="$work/inputs"
mkdir -p "$inputs"/{darwin-arm64,linux-amd64,linux-arm64,windows-amd64}
tar -xf "$mac" -C "$inputs/darwin-arm64" Ratash.app
for spec in amd64:x86_64 arm64:aarch64; do
    name="ratash-$version-${spec#*:}-unknown-linux-gnu"
    tar -xzf "$dist/$name.tar.gz" -C "$inputs/linux-${spec%:*}" --strip-components=2 "$name/desktop/Ratash"
done
name="ratash-$version-x86_64-pc-windows-msvc"
unzip -p "$dist/$name.zip" "$name/desktop/Ratash.exe" >"$inputs/windows-amd64/Ratash.exe"
chmod 0755 "$inputs/windows-amd64/Ratash.exe"

"$work/feed" "$dist" "$inputs" "$previous" "$(python3 mygo/build.py --runtime-id)" "$(python3 mygo/build.py --runtime-id darwin/arm64)"
