#!/bin/sh
set -eu

[ "$#" -eq 3 ] || { echo 'usage: verify-release-macos.sh VERSION REVISION DIRECTORY' >&2; exit 2; }
version=$1
revision=$2
work=$(/usr/bin/mktemp -d)
trap '/bin/rm -rf -- "$work"' EXIT HUP INT TERM
CDPATH= cd -- "$3"

check_binary() {
    binary=$1
    identifier=$2
    /usr/bin/lipo "$binary" -verify_arch "$arch"
    /usr/bin/codesign --verify --strict --verbose=2 \
        -R="anchor apple generic and certificate leaf[field.1.2.840.113635.100.6.1.13] exists and certificate 1[field.1.2.840.113635.100.6.2.6] exists and certificate leaf[subject.OU] = \"7XHD3254Y2\" and identifier \"$identifier\"" "$binary"
    details=$(/usr/bin/codesign -dv --verbose=4 "$binary" 2>&1)
    printf '%s\n' "$details" | grep -q '^Timestamp='
    printf '%s\n' "$details" | grep -q 'flags=.*runtime'
}

for target in aarch64-apple-darwin x86_64-apple-darwin; do
    case "$target" in
        aarch64-*) arch=arm64 ;;
        x86_64-*) arch=x86_64 ;;
    esac
    pkg="ratash-$version-$target.pkg"
    signature=$(LC_ALL=C /usr/sbin/pkgutil --check-signature "$pkg")
    printf '%s\n' "$signature" | grep -E '^ *1\. Developer ID Installer: .+ \(7XHD3254Y2\)$'
    /usr/bin/xcrun stapler validate "$pkg"
    /usr/sbin/spctl --assess --type install --verbose=2 "$pkg"

    expanded="$work/$arch"
    /usr/sbin/pkgutil --expand-full "$pkg" "$expanded"
    [ "$(xmllint --xpath 'string(/pkg-info/@identifier)' "$expanded/PackageInfo")" = io.ratash ]
    [ "$(xmllint --xpath 'string(/pkg-info/@version)' "$expanded/PackageInfo")" = "$version" ]
    payload="$expanded/Payload"
    app="$payload/Applications/Ratash.app"
    plist="$app/Contents/Info.plist"
    [ "$(plutil -extract CFBundleShortVersionString raw "$plist")" = "$version" ]
    [ "$(plutil -extract RatashSourceRevision raw "$plist")" = "$revision" ]
    /usr/bin/codesign --verify --strict --deep "$app"
    check_binary "$app/Contents/MacOS/Ratash" io.ratash.desktop
    check_binary "$payload/usr/local/bin/ratash" ratash
    check_binary "$payload/Library/PrivilegedHelperTools/ratash-core-runtime" io.ratash.core-runtime
    check_binary "$payload/Library/Application Support/ratash/bin/ratash-mihomo" mihomo
    /usr/bin/shasum -a 256 "$pkg" >"$pkg.sha256"
done
