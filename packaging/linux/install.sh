#!/bin/sh
set -eu
umask 022
cd "$(dirname "$0")"
[ "$(uname -s)" = Linux ] && [ "$(uname -m)" = "$(cat architecture)" ] || {
    echo 'Use the Ratash package matching this Linux machine.' >&2
    exit 1
}
action=${1:-install}
owner=$(id -u)
if [ "$action" = update ]; then
    # The desktop already stopped the Supervisor as its original user.
    [ "$owner" = 0 ] && [ -f /etc/ratash/owner ] || exit 1
    owner=${PKEXEC_UID:?Missing desktop user}
    case "$owner" in ''|0|*[!0-9]*) exit 1 ;; esac
    as_root() { "$@"; }
else
    [ "$owner" -ne 0 ] || { echo 'Run as your desktop user. The installer will request sudo.' >&2; exit 1; }
    as_root() { sudo "$@"; }
fi
[ -d /run/systemd/system ] || { echo 'Ratash requires systemd.' >&2; exit 1; }
case "$action" in
    install|update|uninstall) ;;
    *) echo 'Usage: install.sh [install|uninstall]' >&2; exit 2 ;;
esac
if [ -e /usr/local/bin/ratash ] && [ ! -f /etc/ratash/owner ]; then
    echo 'An unmanaged /usr/local/bin/ratash already exists.' >&2
    exit 1
fi
if [ -f /etc/ratash/owner ] && ! grep -qx "OWNER_UID=$owner" /etc/ratash/owner; then
    echo 'Another user owns this installation.' >&2
    exit 1
fi
payload=.
resume=no
cleanup() {
    if [ "$resume" = yes ]; then
        /usr/local/bin/ratash __resume || echo 'Open Ratash to restore the connection.' >&2
    fi
    if [ "$payload" != . ]; then
        sudo -n rm -rf -- "$payload" || true
    fi
}

if [ "$action" != uninstall ]; then
    manifest=$(sha256sum SHA256SUMS)
    sha256sum --check --quiet SHA256SUMS
    # MyGo resolves GTK at runtime and has no link-time GTK dependency.
    if ! /sbin/ldconfig -p | grep -q 'libgtk-3\.so\.0 '; then
        echo 'Install GTK 3 before installing Ratash.' >&2
        exit 1
    fi
fi
if [ "$action" = update ]; then
    systemctl stop ratash.service
else
    sudo -v
    if [ "$action" = install ]; then
        trap cleanup EXIT
        payload=$(sudo mktemp -d /tmp/ratash-install.XXXXXXXX)
        # Read the source as the desktop user. Verify a complete file inventory
        # inside the protected directory before touching the installed service.
        tar -cf - -- * | sudo tar --no-same-owner --no-same-permissions -xf - -C "$payload"
        sudo /bin/sh -ec '
            cd "$1"
            [ -z "$(find . ! -type d ! -type f -print -quit)" ]
            [ "$(sha256sum SHA256SUMS)" = "$2" ]
            find . -type f ! -path ./SHA256SUMS -print0 | sort -z | xargs -0 sha256sum | cmp - SHA256SUMS
        ' verify "$payload" "$manifest"
    fi
    if [ -x /usr/local/bin/ratash ] && [ -f /etc/ratash/owner ]; then
        if [ "$action" = install ]; then
            resume=yes
            ./ratash __pause
        else
            /usr/local/bin/ratash stop --json >/dev/null
        fi
        sudo systemctl disable --now ratash.service
    fi
fi
if [ "$action" = uninstall ]; then
    [ -f /etc/ratash/owner ] || exit 0
    sudo rm -f /etc/systemd/system/ratash.service /etc/ratash/owner /usr/local/bin/ratash \
        /usr/local/share/applications/io.ratash.desktop.desktop \
        /usr/local/share/icons/hicolor/256x256/apps/io.ratash.desktop.png
    sudo rm -rf /usr/local/lib/ratash /usr/local/share/ratash /var/lib/ratash
    sudo systemctl daemon-reload
    exit 0
fi

as_root install -d -m 0755 /etc/ratash /usr/local/lib/ratash/desktop /usr/local/share/ratash
printf 'OWNER_UID=%s\n' "$owner" | as_root tee /etc/ratash/owner >/dev/null
as_root install -Dm 0755 "$payload/ratash" /usr/local/bin/ratash
as_root install -m 0755 "$payload/ratash-mihomo" /usr/local/lib/ratash/ratash-mihomo
as_root install -m 0755 "$payload/desktop/Ratash" /usr/local/lib/ratash/desktop/Ratash
as_root cp -R "$payload/geodata" "$payload/licenses" "$payload/skills" /usr/local/share/ratash/
as_root install -Dm 0644 "$payload/ratash.desktop" /usr/local/share/applications/io.ratash.desktop.desktop
as_root install -Dm 0644 "$payload/io.ratash.desktop.png" /usr/local/share/icons/hicolor/256x256/apps/io.ratash.desktop.png
as_root install -m 0644 "$payload/ratash.service" /etc/systemd/system/ratash.service
as_root systemctl daemon-reload
as_root systemctl enable --now ratash.service
echo 'Open Ratash from your applications menu to connect.'
