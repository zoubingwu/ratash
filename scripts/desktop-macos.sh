#!/bin/sh
set -eu

case "${1:-}" in
    check|test-ui|build) action=$1 ;;
    *) echo 'usage: desktop-macos.sh check|test-ui|build' >&2; exit 2 ;;
esac

root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
CDPATH= cd -- "$root"
version='0.10.1'
arch=$(/usr/bin/uname -m)
case "$(/usr/bin/uname -s)-$arch" in
    Darwin-arm64) digest='cc5d47a2b914517ccf87d1077562daf8c4f1849ae2bd5a885290642f1aa50678' ;;
    Darwin-x86_64) digest='c30785be36c32b79ab788fd0aa60a2b316a4bb188a43daf3311490b36f7835e3' ;;
    *) echo 'The desktop requires an Apple Silicon or Intel Mac.' >&2; exit 1 ;;
esac

# Only the verified archive is cached. Nothing is installed on the build host.
/bin/mkdir -p target/tools
work_dir=$(/usr/bin/mktemp -d "$root/target/nsh.XXXXXX")
trap '/bin/rm -rf -- "$work_dir"' EXIT HUP INT TERM
archive="$root/target/tools/nsh-$version-macos-$arch.tar.gz"
verified() {
    [ -f "$1" ] && [ "$(/usr/bin/shasum -a 256 "$1" | /usr/bin/awk '{print $1}')" = "$digest" ]
}
if ! verified "$archive"; then
    curl --fail --location --retry 3 --proto '=https' --proto-redir '=https' --tlsv1.2 \
        "https://github.com/longbridge/nsh/releases/download/v$version/nsh-macos-$arch.tar.gz" \
        --output "$work_dir/nsh.tar.gz"
    verified "$work_dir/nsh.tar.gz" || {
        echo "Native Shell archive failed SHA-256 verification: $archive" >&2
        exit 1
    }
    /bin/mv "$work_dir/nsh.tar.gz" "$archive"
fi
/usr/bin/tar -xzf "$archive" -C "$work_dir"
nsh="$work_dir/nsh/bin/nsh"

if [ "$action" = 'check' ]; then
    manifest='gui/ext/ratash-native/Cargo.toml'
    cargo fmt --manifest-path "$manifest" -- --check
    cargo clippy --locked --manifest-path "$manifest" --all-targets -- -D warnings
    "$nsh" check gui
    exit 0
fi

if [ "$action" = 'test-ui' ]; then
    "$nsh" test gui/tests/desktop.test.ts --target macos --headless --release
    exit 0
fi

app_version=$(/usr/bin/sed -n 's/^version = "\([^"]*\)"/\1/p' Cargo.toml | /usr/bin/head -n 1)
CARGO_PROFILE_RUNNER_OPT_LEVEL=s "$nsh" package gui --target macos --arch "$arch" \
    --app-version "$app_version" --icon "$root/gui/assets/ratash.svg" --out "$work_dir/out"
app="$work_dir/out/Ratash.app"
/usr/bin/codesign --force --options runtime --sign - "$app"
/usr/bin/codesign --verify --strict --deep "$app"
/usr/bin/lipo "$app/Contents/MacOS/Ratash" -verify_arch "$arch"
/bin/mkdir -p target/desktop
/bin/rm -rf -- target/desktop/Ratash.app
/bin/mv "$app" target/desktop/
echo "$root/target/desktop/Ratash.app"
