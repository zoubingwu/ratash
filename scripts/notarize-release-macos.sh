#!/bin/sh
set -eu
: "${APPLE_ID:?Missing Apple ID}" "${APPLE_APP_SPECIFIC_PASSWORD:?Missing app-specific password}"
: "${RUNNER_TEMP:?}" "${GITHUB_SHA:?}" "${VERSION:?}"
cd "$RUNNER_TEMP/submission"
pkg="ratash-$VERSION-aarch64-apple-darwin.pkg"
[ -s "$pkg" ]

notary() {
    xcrun notarytool "$@" --apple-id "$APPLE_ID" --team-id 7XHD3254Y2 \
        --password "$APPLE_APP_SPECIFIC_PASSWORD" --output-format json
}

case "${1:-}" in
    check)
        notary history >/dev/null
        echo 'Apple accepted the notary credentials.'
        ;;
    submit)
        shasum -a 256 "$pkg" >"$pkg.sha256"
        notary submit "$pkg" --no-wait >"$RUNNER_TEMP/response.json"
        jq -e --arg sha "$GITHUB_SHA" 'select(.id != null) | {id, revision: $sha}' \
            "$RUNNER_TEMP/response.json" >receipt.json
        jq -r '"Submitted to Apple as " + .id' receipt.json
        ;;
    finish)
        id=$(jq -er --arg sha "$GITHUB_SHA" 'select(.revision == $sha) | .id' receipt.json)
        shasum -a 256 -c "$pkg.sha256"
        echo "Checking Apple submission $id"
        notary wait "$id" --timeout 15m >"$RUNNER_TEMP/status.json"
        jq -e --arg id "$id" '.id == $id and .status == "Accepted"' "$RUNNER_TEMP/status.json" >/dev/null || {
            echo "Apple did not accept submission $id." >&2
            exit 1
        }
        xcrun stapler staple "$pkg"
        mkdir -p "$GITHUB_WORKSPACE/dist"
        mv "$pkg" "$GITHUB_WORKSPACE/dist/"
        ;;
    *) echo 'Expected check, submit or finish.' >&2; exit 2 ;;
esac
