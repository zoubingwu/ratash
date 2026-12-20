#!/bin/sh
set -eu
unset GITHUB_TOKEN GH_TOKEN
[ "$#" -eq 0 ] || { echo 'Usage: scripts/release.sh' >&2; exit 1; }
exec gh workflow run release.yml --repo zoubingwu/ratash --ref main
