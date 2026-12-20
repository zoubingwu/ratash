#!/bin/sh
set -eu
umask 022
cd "$(dirname "$0")"
[ "$(uname -s)" = Linux ] && [ "$(uname -m)" = "$(cat architecture)" ] || {
    echo 'Use the Ratash package matching this Linux machine.' >&2
    exit 1
}
owner=$(id -u)
[ "$owner" -ne 0 ] || { echo 'Run as your desktop user. The installer will request sudo.' >&2; exit 1; }
[ -d /run/systemd/system ] || { echo 'Ratash requires systemd.' >&2; exit 1; }
case "${1:-install}" in
    install|uninstall) ;;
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
if [ "${1:-install}" = install ]; then
    sha256sum --check --quiet SHA256SUMS
    if ldd desktop/Ratash | grep -q 'not found'; then
        echo 'Install GTK 4.14 or later and the missing runtime libraries before installing Ratash.' >&2
        exit 1
    fi
fi
sudo -v
if [ -x /usr/local/bin/ratash ] && [ -f /etc/ratash/owner ]; then
    /usr/local/bin/ratash stop --json >/dev/null
    sudo systemctl disable --now ratash.service
fi
if [ "${1:-install}" = uninstall ]; then
    [ -f /etc/ratash/owner ] || exit 0
    sudo rm -f /etc/systemd/system/ratash.service /etc/ratash/owner /usr/local/bin/ratash \
        /usr/local/share/applications/io.ratash.desktop.desktop \
        /usr/local/share/icons/hicolor/256x256/apps/io.ratash.desktop.png
    sudo rm -rf /usr/local/lib/ratash /usr/local/share/ratash /var/lib/ratash
    sudo systemctl daemon-reload
    exit 0
fi

sudo install -d -m 0755 /etc/ratash /usr/local/lib/ratash/desktop /usr/local/share/ratash
printf 'OWNER_UID=%s\n' "$owner" | sudo tee /etc/ratash/owner >/dev/null
sudo install -Dm 0755 ratash /usr/local/bin/ratash
sudo install -m 0755 ratash-mihomo /usr/local/lib/ratash/ratash-mihomo
sudo install -m 0755 desktop/Ratash /usr/local/lib/ratash/desktop/Ratash
sudo cp -R desktop/nsh /usr/local/lib/ratash/desktop/
sudo cp -R geodata licenses /usr/local/share/ratash/
sudo install -Dm 0644 ratash.desktop /usr/local/share/applications/io.ratash.desktop.desktop
sudo install -Dm 0644 desktop/io.ratash.desktop.png /usr/local/share/icons/hicolor/256x256/apps/io.ratash.desktop.png
sudo install -m 0644 ratash.service /etc/systemd/system/ratash.service
sudo systemctl daemon-reload
sudo systemctl enable --now ratash.service
echo 'Open Ratash from your applications menu to connect.'
