#!/bin/sh

set -eu

fail() {
  echo "$1" >&2
  exit 1
}

test "$(uname -s)" = "Darwin" || fail "Release benchmark capture requires macOS."
test "$#" -eq 1 || fail "Usage: capture-release-benchmarks-macos.sh <new-output-directory>"

invocation_directory=$(pwd)
project_root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
cd "$project_root"
test -z "$(git status --porcelain --untracked-files=all)" || \
  fail "Release benchmark capture requires a clean Git working tree and index."

output=$1
case "$output" in
  /*) ;;
  *) output=$invocation_directory/$output ;;
esac
test ! -e "$output" || fail "The benchmark output directory already exists."
/bin/mkdir -p "$output/samples"

temporary=$(mktemp -d "${TMPDIR:-/tmp}/ratash-release-capture.XXXXXX")
active_collector=

stop_active_collector() {
  if test -n "$active_collector"; then
    kill -TERM "$active_collector" 2>/dev/null || true
    wait "$active_collector" 2>/dev/null || true
    active_collector=
  fi
}

cleanup_and_exit() {
  status=$?
  trap - 0 HUP INT TERM
  stop_active_collector
  rm -rf "$temporary"
  exit "$status"
}

interrupt_and_exit() {
  status=$1
  trap - 0 HUP INT TERM
  stop_active_collector
  rm -rf "$temporary"
  exit "$status"
}

run_collector() {
  "$collector" "$@" &
  active_collector=$!
  if wait "$active_collector"; then
    status=0
  else
    status=$?
  fi
  active_collector=
  return "$status"
}

trap cleanup_and_exit 0
trap 'interrupt_and_exit 129' HUP
trap 'interrupt_and_exit 130' INT
trap 'interrupt_and_exit 143' TERM

export CGO_ENABLED=1 MACOSX_DEPLOYMENT_TARGET=14.0
export CGO_CFLAGS='-O2 -g -mmacosx-version-min=14.0' CGO_LDFLAGS='-O2 -g -mmacosx-version-min=14.0'
release_binary="$temporary/ratash"
collector="$temporary/benchmark"
go build -mod=readonly -trimpath -buildvcs=false -ldflags='-s -w -buildid=' -o "$release_binary" ./cmd/ratash
go build -mod=readonly -trimpath -buildvcs=false -ldflags='-s -w -buildid=' -o "$collector" ./scripts/benchmark

run_collector generate "$output/workload"
manifest="$output/workload/workload-manifest-v1.json"

warmup=1
while test "$warmup" -le 2; do
  run_collector collect "$manifest" "$release_binary" "$temporary/warmup-$(printf '%02d' "$warmup").json"
  warmup=$((warmup + 1))
done

sample=1
while test "$sample" -le 10; do
  run_collector collect "$manifest" "$release_binary" "$output/samples/sample-$(printf '%02d' "$sample").json"
  sample=$((sample + 1))
done

run_collector capture "$manifest" "$output/samples" "$release_binary" "$output/benchmark-report-v1.json"
echo "$output/benchmark-report-v1.json"
