#!/bin/sh
set -eu

cd "$(dirname "$0")/.."
tags=mygo_nowebview,mygo_noinspector,mygo_nodownload,netgo
case "${1:-}" in
    build) exec python3 mygo/build.py darwin/arm64 ;;
    check)
        cd mygo
        go vet -mod=readonly -tags="$tags" ./...
        exec go test -mod=readonly -tags="$tags" ./... ;;
    test-ui)
        mkdir -p target/mygo
        go build -mod=readonly -o target/mygo/contract ./internal/ipc/testdata/desktop
        cd mygo
        exec go test -race -count=1 -mod=readonly -tags="$tags,ratash_contract" ./... ;;
    *) echo 'usage: desktop-macos.sh check|test-ui|build' >&2; exit 2 ;;
esac
