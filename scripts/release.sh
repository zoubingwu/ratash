#!/bin/sh
set -eu
unset GITHUB_TOKEN GH_TOKEN
[ "$#" -eq 1 ] || { echo 'Usage: scripts/release.sh vX.Y.Z' >&2; exit 1; }
exec gh workflow run release.yml --repo zoubingwu/ratash --ref main -f tag="$1"
