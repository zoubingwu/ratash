#!/bin/sh
set -eu

fail() { echo "$*" >&2; exit 1; }
[ "$#" -eq 1 ] || fail 'usage: sign-release-macos.sh CI_RUN_ID'
case "$1" in ''|*[!0-9]*) fail 'Expected a numeric CI run ID.' ;; esac
: "${RATASH_NOTARY_PROFILE:?Set RATASH_NOTARY_PROFILE to a notarytool keychain profile.}"
unset GITHUB_TOKEN RATASH_TEST_ALLOW_CUSTOM_GEODATA_MANIFEST
CDPATH= cd -- "$(dirname -- "$0")/.."
[ -z "$(git status --porcelain)" ] || fail 'Sign from a clean checkout.'
revision=$(git rev-parse HEAD)
version=$(sed -n 's/^version = "\([^"]*\)"/\1/p' Cargo.toml | head -1)
repository=zoubingwu/ratash
run=$(gh api "repos/$repository/actions/runs/$1")
printf '%s' "$run" | jq -e --arg sha "$revision" '
    .path == ".github/workflows/ci.yml" and .event == "push" and .head_branch == "main"
    and .conclusion == "success" and .head_sha == $sha
' >/dev/null || fail 'Expected a successful main CI run for this commit.'

identity() {
    security find-identity -v -p basic | awk -F'"' -v type="$1" \
        '$2 ~ ("^Developer ID " type ": .+ \\(7XHD3254Y2\\)$") { print $2; exit }'
}
application=$(identity Application)
installer=$(identity Installer)
[ -n "$application" ] && [ -n "$installer" ] || fail 'Missing Developer ID signing identities.'
work="$PWD/target/signing/$revision/$1"
out="$work/packages"
mkdir -p "$out"
targets='aarch64-apple-darwin x86_64-apple-darwin'

# Keep the exact submitted packages and receipts across retries.
for target in $targets; do
    pkg="$out/ratash-$version-$target.pkg"
    receipt="$work/$target.json"
    if [ ! -f "$pkg" ]; then
        [ ! -e "$receipt" ] || fail "Missing submitted package for $target."
        inputs=$(mktemp -d "$work/inputs.XXXXXX")
        gh run download "$1" --repo "$repository" --name "ratash-$target" --dir "$inputs"
        tar -xf "$inputs/$target.tar" -C "$inputs"
        expected=$(jq -er --arg target "$target" '.targets[$target].sha256' packaging/macos/package-contract-v1.json)
        [ "$(shasum -a 256 "$inputs/mihomo.gz" | awk '{print $1}')" = "$expected" ] || fail 'Mihomo archive mismatch.'
        gzip -dc "$inputs/mihomo.gz" >"$inputs/mihomo"
        plutil -insert RatashSourceRevision -string "$revision" "$inputs/Ratash.app/Contents/Info.plist"
        ./scripts/package-macos.sh \
            --version "$version" --target "$target" --ratash "$inputs/ratash" --app "$inputs/Ratash.app" \
            --mihomo "$inputs/mihomo" --mihomo-sha256 "$(shasum -a 256 "$inputs/mihomo" | awk '{print $1}')" \
            --mihomo-license "$inputs/Mihomo-GPL-3.0.txt" \
            --geodata-directory "$inputs/geodata" \
            --geodata-manifest fixtures/mihomo/v1.19.28/geodata-manifest.json \
            --geodata-license "$inputs/MetaCubeX-meta-rules-dat-GPL-3.0.txt" \
            --application-identity "$application" --installer-identity "$installer" --output "$inputs/packages"
        mv "$inputs/packages/ratash-$version-$target.pkg" "$pkg"
        rm -rf -- "$inputs"
    fi
    if [ ! -s "$receipt" ]; then
        xcrun notarytool submit "$pkg" --keychain-profile "$RATASH_NOTARY_PROFILE" \
            --no-wait --output-format json >"$receipt.tmp"
        jq -e '.id' "$receipt.tmp"
        mv "$receipt.tmp" "$receipt"
    fi
done

for target in $targets; do
    pkg="$out/ratash-$version-$target.pkg"
    id=$(jq -er '.id' "$work/$target.json")
    echo "Checking $target submission $id"
    xcrun notarytool wait "$id" --keychain-profile "$RATASH_NOTARY_PROFILE" \
        --timeout 15m --output-format json >"$work/$target-status.json"
    jq -e '.status == "Accepted"' "$work/$target-status.json" >/dev/null || fail "Apple did not accept $id."
    if ! xcrun stapler validate "$pkg" >/dev/null 2>&1; then
        xcrun stapler staple "$pkg"
    fi
done

./scripts/verify-release-macos.sh "$version" "$revision" "$out"
echo "Verified $out"
