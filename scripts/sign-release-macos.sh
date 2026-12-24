#!/bin/sh
set -eu
umask 022
unset RATASH_TEST_ALLOW_CUSTOM_GEODATA_MANIFEST
: "${MACOS_APPLICATION_P12:?Missing Developer ID Application identity}"
: "${MACOS_INSTALLER_P12:?Missing Developer ID Installer identity}"
: "${MACOS_P12_PASSWORD:?Missing signing identity password}"
: "${RUNNER_TEMP:?}" "${RELEASE_SHA:?}" "${VERSION:?}"
[ "${GITHUB_ACTIONS:-}" = true ]
[ "$GITHUB_REF" = refs/heads/main ]
[ "$(git rev-parse HEAD)" = "$RELEASE_SHA" ]

work=$(mktemp -d "$RUNNER_TEMP/ratash-sign.XXXXXX")
keychain="$work/signing.keychain-db"
previous=$(security default-keychain -d user | cut -d '"' -f 2)

cleanup() {
    security list-keychains -d user -s "$previous" || true
    security delete-keychain "$keychain" 2>/dev/null || true
    rm -rf -- "$work"
}
trap cleanup EXIT
trap 'exit 1' HUP INT TERM

target=aarch64-apple-darwin
inputs="$work/inputs"
mkdir "$inputs"
tar -xf "$RUNNER_TEMP/inputs/$target.tar" -C "$inputs"
expected=$(jq -er --arg target "$target" '.targets[$target].sha256' packaging/macos/package-contract-v1.json)
[ "$(shasum -a 256 "$inputs/mihomo.gz" | awk '{print $1}')" = "$expected" ] || {
    echo 'Mihomo archive mismatch.' >&2
    exit 1
}
gzip -dc "$inputs/mihomo.gz" >"$inputs/mihomo"
plutil -insert RatashSourceRevision -string "$RELEASE_SHA" "$inputs/Ratash.app/Contents/Info.plist"

password=$(openssl rand -hex 32)
security create-keychain -p "$password" "$keychain"
security set-keychain-settings -lut 1800 "$keychain"
security unlock-keychain -p "$password" "$keychain"
security list-keychains -d user -s "$keychain" "$previous"
import_identity() (
    umask 077
    printf '%s' "$1" | /usr/bin/base64 -D >"$work/identity.p12"
    security import "$work/identity.p12" -f pkcs12 -k "$keychain" -P "$MACOS_P12_PASSWORD" \
        -T /usr/bin/codesign -T /usr/bin/productsign
    rm -f "$work/identity.p12"
)
import_identity "$MACOS_APPLICATION_P12"
import_identity "$MACOS_INSTALLER_P12"
unset MACOS_APPLICATION_P12 MACOS_INSTALLER_P12 MACOS_P12_PASSWORD
security set-key-partition-list -S apple-tool:,apple:,codesign: -s -k "$password" "$keychain" >/dev/null
unset password

identity() {
    security find-identity -v -p basic "$keychain" | awk -F'"' -v type="$1" \
        '$2 ~ ("^Developer ID " type ": .+ \\(7XHD3254Y2\\)$") { print $2; exit }'
}
application=$(identity Application)
installer=$(identity Installer)
[ -n "$application" ] && [ -n "$installer" ] || {
    echo 'Missing valid Developer ID signing identities for the Ratash team.' >&2
    exit 1
}

./scripts/package-macos.sh \
    --version "$VERSION" --target "$target" --ratash "$inputs/ratash" --app "$inputs/Ratash.app" \
    --mihomo "$inputs/mihomo" --mihomo-sha256 "$(shasum -a 256 "$inputs/mihomo" | awk '{print $1}')" \
    --mihomo-license "$inputs/Mihomo-GPL-3.0.txt" \
    --geodata-directory "$inputs/geodata" \
    --geodata-manifest fixtures/mihomo/v1.19.35/geodata-manifest.json \
    --geodata-license "$inputs/MetaCubeX-meta-rules-dat-GPL-3.0.txt" \
    --application-identity "$application" --installer-identity "$installer" --output "$RUNNER_TEMP/submission"
LC_ALL=C pkgutil --check-signature "$RUNNER_TEMP/submission/ratash-$VERSION-$target.pkg" |
    grep -E '^ *1\. Developer ID Installer: .+ \(7XHD3254Y2\)$'
