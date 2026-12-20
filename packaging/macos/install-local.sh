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
    *-x86_64-apple-darwin-*) expected_machine='x86_64' ;;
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

(
    CDPATH= cd -- "$script_dir"
    /usr/bin/shasum -a 256 -c "$package_name.sha256"
)

/usr/bin/sudo -v
restart=false
if [ -x /usr/local/bin/ratash ]; then
    stopped=$(/usr/local/bin/ratash stop --json)
    restart=$(printf '%s' "$stopped" | /usr/bin/plutil -extract data.changed raw -o - -)
fi

owner_uid=$(/usr/bin/id -u)
/usr/bin/sudo /usr/bin/env RATASH_OWNER_UID="$owner_uid" \
    /usr/sbin/installer \
    -allowUntrusted \
    -pkg "$package" \
    -target /

/usr/local/bin/ratash --version
/usr/bin/sudo /bin/launchctl print 'system/io.ratash.core-runtime' >/dev/null
if [ "$restart" = true ]; then
    /usr/local/bin/ratash start --json
fi
echo 'Ratash is installed. Open Ratash in Applications.'
