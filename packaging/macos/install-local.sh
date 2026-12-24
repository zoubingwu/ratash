#!/bin/sh
set -eu

package_name='@PACKAGE_NAME@'
script_dir=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
package="$script_dir/$package_name"
checksum="$package.sha256"

system_version=$(/usr/bin/sw_vers -productVersion)
if [ "${system_version%%.*}" -lt 14 ]; then
    echo 'Ratash requires macOS 14 or later.' >&2
    exit 1
fi
if /usr/bin/pgrep -f '^/Applications/Ratash[.]app/Contents/MacOS/Ratash([[:space:]]|$)' >/dev/null; then
    echo 'Quit Ratash from the menu bar and try again.' >&2
    exit 1
fi

case "$package_name" in
    *-aarch64-apple-darwin-*) expected_machine='arm64' ;;
    *)
        echo 'The Ratash package architecture is unavailable.' >&2
        exit 1
        ;;
esac
if [ "$(/usr/bin/uname -m)" != "$expected_machine" ]; then
    echo "This Ratash package requires $expected_machine." >&2
    exit 1
fi
if [ "$(/usr/bin/id -u)" -eq 0 ]; then
    echo 'Run this script as your normal macOS user. It will request sudo itself.' >&2
    exit 1
fi
if [ ! -f "$package" ] || [ ! -f "$checksum" ]; then
    echo "Place $package_name and its .sha256 file next to this script." >&2
    exit 1
fi

expected=$(/bin/cat "$checksum")
actual=$(/usr/bin/shasum -a 256 "$package")
[ "${actual%% *}  $package_name" = "$expected" ] || exit 1
/usr/bin/sudo -v
work=$(/usr/bin/sudo /usr/bin/mktemp -d /private/tmp/ratash-local.XXXXXXXX)
resume=false
cleanup() {
    if [ "$resume" = true ]; then
        /usr/local/bin/ratash __resume || echo 'Open Ratash to restore the connection.' >&2
    fi
    /usr/bin/sudo -n /bin/rm -f "$work/$package_name"
    /usr/bin/sudo -n /bin/rmdir "$work"
}
trap cleanup EXIT
/usr/bin/sudo /usr/bin/tee "$work/$package_name" <"$package" >/dev/null
actual=$(/usr/bin/sudo /usr/bin/shasum -a 256 "$work/$package_name")
[ "${actual%% *}  $package_name" = "$expected" ] || exit 1
if /usr/bin/pgrep -f '^(/usr/local/bin|/Applications/Ratash[.]app/Contents/Helpers)/ratash __supervisor([[:space:]]|$)' >/dev/null; then
    /usr/local/bin/ratash __pause || {
        echo 'Stop the running legacy Supervisor before installing a local build.' >&2
        exit 1
    }
    resume=true
fi

owner_uid=$(/usr/bin/id -u)
/usr/bin/sudo /usr/bin/env RATASH_OWNER_UID="$owner_uid" \
    /usr/sbin/installer \
    -allowUntrusted \
    -pkg "$work/$package_name" \
    -target /

/usr/local/bin/ratash --version
/usr/bin/sudo /bin/launchctl print 'system/io.ratash.core-runtime' >/dev/null
echo 'Ratash is installed. Open Ratash in Applications.'
