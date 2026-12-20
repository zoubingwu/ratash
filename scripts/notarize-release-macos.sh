#!/bin/sh
set -eu
: "${APPLE_ID:?Missing Apple ID}" "${APPLE_APP_SPECIFIC_PASSWORD:?Missing app-specific password}"
: "${RUNNER_TEMP:?}" "${RELEASE_SHA:?}"
cd "$RUNNER_TEMP/submission"
if [ "${1:-}" != status ]; then
    pkg="ratash-${VERSION:?}-aarch64-apple-darwin.pkg"
    [ -s "$pkg" ]
fi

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
        jq -e --arg sha "$RELEASE_SHA" 'select(.id | test("^[0-9a-fA-F-]{36}$")) | {id, revision: $sha}' \
            "$RUNNER_TEMP/response.json" >receipt.json
        echo 'Submitted to Apple. The submission ID is in receipt.json.'
        ;;
    status|finish)
        id=$(jq -er --arg sha "$RELEASE_SHA" 'select(.revision == $sha) | .id' receipt.json)
        echo "::add-mask::$id"
        if [ "$1" = finish ]; then
            shasum -a 256 -c "$pkg.sha256"
        fi
        response="$RUNNER_TEMP/status.json"
        if ! notary info "$id" >"$response"; then
            sleep 5
            notary info "$id" >"$response"
        fi
        status=$(jq -er --arg id "$id" '
            select(.id == $id) |
            if .status == "Accepted" then "accepted"
            elif .status == "In Progress" then "pending"
            else error("Apple did not accept the package. Check the notarization log.")
            end' "$response")
        if [ "$1" = status ] && { [ "$status" = accepted ] || [ "${LAST:?}" = false ]; }; then
            echo "status=$status" >>"$GITHUB_OUTPUT"
            exit 0
        fi
        if [ "$status" != accepted ]; then
            echo 'Still processing. Re-run failed jobs after Apple accepts the submission.' >&2
            exit 1
        fi
        xcrun stapler staple "$pkg"
        mkdir -p "$GITHUB_WORKSPACE/dist"
        mv "$pkg" "$GITHUB_WORKSPACE/dist/"
        ;;
    *) echo 'Expected check, submit, status or finish.' >&2; exit 2 ;;
esac
