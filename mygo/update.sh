#!/bin/sh
# Detached user process. Only the verified, private copy is installed as root.
set -eu
PATH=/usr/bin:/bin:/usr/sbin:/sbin
export PATH
cli=/usr/local/bin/ratash
stage=$(pwd -P)
package="$stage/$RATASH_UPDATE_NAME"
cd /
trap 'rm -f "$package"' EXIT
attempt=0
while kill -0 "$RATASH_UPDATE_PID" 2>/dev/null; do
    [ "$attempt" -lt 300 ] || exit 1
    sleep 0.1
    attempt=$((attempt + 1))
done

install_macos() {
    /usr/bin/osascript - "$package" "$RATASH_UPDATE_SHA" "$(id -u)" "$1" "$RATASH_UPDATE_ROOT" <<'APPLESCRIPT'
on run argv
    set installCommand to "/bin/sh -c " & quoted form of (item 4 of argv) & " update " & quoted form of (item 1 of argv) & " " & quoted form of (item 2 of argv) & " " & quoted form of (item 3 of argv) & " " & quoted form of (item 5 of argv)
    do shell script installCommand with administrator privileges
end run
APPLESCRIPT
}

install_update() {
    if [ "$(uname -s)" = Darwin ]; then
        install_macos '
            set -eu
            work=$(/usr/bin/mktemp -d /private/tmp/ratash.XXXXXXXX)
            trap "/bin/rm -rf $work" EXIT
            /bin/cp "$1" "$work/update.pkg"
            cd "$work"
            [ "$(/usr/bin/shasum -a 256 update.pkg)" = "$2  update.pkg" ]
            /usr/sbin/spctl --assess --type install update.pkg
            /usr/bin/sudo -H -u "#$3" /usr/bin/env RATASH_STATE_DIR="$4" /usr/local/bin/ratash __pause
            RATASH_OWNER_UID=$3 /usr/sbin/installer -pkg "$work/update.pkg" -target /
        '
    else
        /usr/bin/pkexec /bin/sh -c '
            set -eu
            work=$(mktemp -d /tmp/ratash.XXXXXXXX)
            trap "rm -rf $work" EXIT
            cp "$1" "$work/update.tar.gz"
            cd "$work"
            [ "$(sha256sum update.tar.gz)" = "$2  update.tar.gz" ]
            tar -xzf update.tar.gz --no-same-owner
            cd ratash-*/
            user=$(id -nu "$PKEXEC_UID")
            /usr/sbin/runuser -u "$user" -- /usr/bin/env RATASH_STATE_DIR="$3" /usr/local/bin/ratash __pause
            /bin/sh ./install.sh update
        ' update "$package" "$RATASH_UPDATE_SHA" "$RATASH_UPDATE_ROOT"
    fi
}

error=''
install_update || error='The update was cancelled or could not be installed.'
"$cli" __resume || error='Could not restore the connection. Open Ratash to reconnect.'
if [ "$(uname -s)" = Darwin ]; then
    /usr/bin/open /Applications/Ratash.app
    if [ -n "$error" ]; then
        /usr/bin/osascript -e "display alert \"Ratash\" message \"$error\""
    fi
else
    /usr/local/lib/ratash/desktop/Ratash &
    if [ -n "$error" ]; then
        notify-send Ratash "$error" || zenity --error --text="$error"
    fi
fi
