#!/bin/sh
set -eu

download_url='https://github.com/zoubingwu/ratash/releases'
package_identifier='io.ratash'
ratash_binary='/usr/local/bin/ratash'
installed_uninstaller='/usr/local/share/ratash/uninstall.sh'
temporary_directory=''
protected_directory=''
resume=false

usage() {
    echo 'Usage: install.sh [install|update|uninstall]'
    echo
    echo '  install     Install the latest release or update an existing installation.'
    echo '  update      Update an existing installation to the latest release.'
    echo '  uninstall   Remove Ratash while preserving user Profiles and rules.'
}

fail() {
    echo "Ratash: $*" >&2
    exit 1
}

progress() {
    echo "Ratash: $*"
}

cleanup() {
    if [ "$resume" = true ]; then
        "$ratash_binary" __resume || echo 'Ratash: Open Ratash to restore the connection.' >&2
    fi
    if [ -n "$protected_directory" ]; then
        /usr/bin/sudo -n /bin/rm -rf -- "$protected_directory" || true
    fi
    if [ -n "$temporary_directory" ] && [ -d "$temporary_directory" ]; then
        /bin/rm -rf -- "$temporary_directory"
    fi
}

download() {
    source_url=$1
    destination=$2
    /usr/bin/curl --disable \
        --fail \
        --silent \
        --show-error \
        --location \
        --proto '=https' \
        --proto-redir '=https' \
        --tlsv1.2 \
        --retry 3 \
        --output "$destination" \
        "$source_url"
}

is_installed() {
    /usr/sbin/pkgutil --pkg-info "$package_identifier" >/dev/null 2>&1
}

installed_version() {
    /usr/sbin/pkgutil --pkg-info "$package_identifier" 2>/dev/null \
        | /usr/bin/sed -n 's/^version: //p'
}

is_release_version() {
    candidate=$1
    case "$candidate" in
        '' | .* | *. | *..* | *[!0-9.]*) return 1 ;;
    esac

    previous_ifs=$IFS
    IFS=.
    set -- $candidate
    IFS=$previous_ifs
    [ "$#" -eq 3 ] || return 1
    for component in "$@"; do
        case "$component" in
            '' | *[!0-9]*) return 1 ;;
        esac
    done
}

latest_release() {
    manifest=$1
    download "$download_url/latest/download/latest.json" "$manifest"
    version=$(
        /usr/bin/sed -n 's/^{"version":"\([0-9][0-9.]*\)"}$/\1/p' "$manifest"
    )
    if [ "$(/usr/bin/wc -l <"$manifest")" -ne 1 ] \
        || ! is_release_version "$version"; then
        fail 'The latest Ratash release metadata is invalid.'
    fi
    echo "v$version"
}

require_macos_user() {
    [ "$(/usr/bin/uname -s)" = 'Darwin' ] || fail 'The installer supports macOS.'
    [ "$(/usr/bin/id -u)" -ne 0 ] \
        || fail 'Run this script as your normal macOS user. It will request sudo itself.'
}

require_supported_system() {
    system_version=$(/usr/bin/sw_vers -productVersion)
    [ "${system_version%%.*}" -ge 14 ] || fail 'Ratash requires macOS 14 or later.'
}

require_desktop_closed() {
    if /usr/bin/pgrep -f '^/Applications/Ratash[.]app/Contents/MacOS/Ratash([[:space:]]|$)' >/dev/null; then
        fail 'Quit Ratash from the menu bar and try again.'
    fi
}

release_target() {
    [ "$(/usr/bin/uname -m)" = arm64 ] || [ "$(/usr/sbin/sysctl -n sysctl.proc_translated 2>/dev/null || true)" = 1 ] \
        || fail 'Ratash requires a Mac with Apple silicon.'
    echo 'aarch64-apple-darwin'
}

make_temporary_directory() {
    /usr/bin/mktemp -d '/tmp/ratash-install.XXXXXX'
}

verify_package() {
    file=$1
    shift
    actual=$("$@" /usr/bin/shasum -a 256 "$file")
    [ "${actual%% *}  $package_name" = "$expected" ] || fail 'The installer checksum does not match.'
    signature=$("$@" /usr/bin/env LC_ALL=C /usr/sbin/pkgutil --check-signature "$file")
    printf '%s\n' "$signature" | /usr/bin/grep -Eq '^ *1\. Developer ID Installer: .+ \(7XHD3254Y2\)$' \
        || fail 'The installer was not signed by the Ratash developer.'
    "$@" /usr/sbin/spctl --assess --type install "$file"
}

acquire_privileges() {
    /usr/bin/sudo -v
}

pause_ratash() {
    [ -x "$ratash_binary" ] || return 0
    resume=true
    if "$ratash_binary" __pause 2>/dev/null; then
        return
    fi
    # Older launchers have no maintenance mode. Use the signed incoming CLI
    # as the desktop user so upgrading never needs an explicit Disconnect.
    expanded="$temporary_directory/expanded"
    /usr/sbin/pkgutil --expand-full "$package" "$expanded"
    helper="$expanded/Payload/usr/local/bin/ratash"
    /usr/bin/codesign --verify --strict -R='anchor apple generic and identifier "ratash" and certificate leaf[subject.OU] = "7XHD3254Y2"' "$helper"
    "$helper" __pause
}

install_package() {
    package=$1
    owner_uid=$(/usr/bin/id -u)
    /usr/bin/sudo /usr/bin/env RATASH_OWNER_UID="$owner_uid" \
        /usr/sbin/installer \
        -pkg "$package" \
        -target /
}

verify_installation() {
    expected_version=$1
    installed=$(installed_version)
    [ "$installed" = "$expected_version" ] \
        || fail "The installed package reports version ${installed:-unknown}; expected $expected_version."
    [ -x /Applications/Ratash.app/Contents/MacOS/Ratash ] || fail 'The Ratash app is missing.'
    /usr/local/bin/ratash --version
    /usr/bin/sudo /bin/launchctl print 'system/io.ratash.core-runtime' >/dev/null
}

has_installed_uninstaller() {
    is_installed && [ -f "$installed_uninstaller" ] && [ -x "$installed_uninstaller" ] || return 1
    /usr/sbin/pkgutil --files "$package_identifier" | /usr/bin/grep -Fxq 'usr/local/share/ratash/uninstall.sh' || return 1
    for entry in /usr /usr/local /usr/local/share /usr/local/share/ratash "$installed_uninstaller"; do
        [ ! -L "$entry" ] && [ "$(/usr/bin/stat -f '%u' "$entry")" = 0 ] || return 1
        mode=$(/usr/bin/stat -f '%Lp' "$entry") || return 1
        [ $((0$mode & 022)) -eq 0 ] || return 1
        # Extended ACLs may grant writes independently of the mode bits.
        case "$(/bin/ls -lde "$entry")" in *" allow "*) return 1 ;; esac
    done
}

ratash_artifact_exists() {
    [ -e "$ratash_binary" ] || [ -d /Applications/Ratash.app ]
}

run_uninstaller() {
    has_installed_uninstaller || fail 'The installed uninstaller is not trusted.'
    /usr/bin/sudo "$installed_uninstaller"
}

install_release() {
    requested_action=$1
    current_version=''
    if is_installed; then
        current_version=$(installed_version)
    elif [ "$requested_action" = 'update' ]; then
        fail 'Ratash is not installed. Run the install command first.'
    fi

    require_supported_system
    target=$(release_target)
    temporary_directory=$(make_temporary_directory)
    progress 'Checking for the latest release...'
    tag=$(latest_release "$temporary_directory/latest.json")
    version=${tag#v}
    if [ "$current_version" = "$version" ]; then
        echo "Ratash $version is already up to date."
        return
    fi

    package_name="ratash-$version-$target.pkg"
    asset_url="$download_url/download/$tag/$package_name"
    package="$temporary_directory/$package_name"
    checksum="$package.sha256"

    progress "Downloading version $version for this Mac..."
    download "$asset_url" "$package"
    download "$asset_url.sha256" "$checksum"
    progress 'Verifying the downloaded package...'
    expected=$(/bin/cat "$checksum")
    verify_package "$package"
    require_desktop_closed
    progress 'Requesting administrator access...'
    acquire_privileges
    protected_directory=$(/usr/bin/sudo /usr/bin/mktemp -d /private/tmp/ratash-install.XXXXXXXX)
    protected_package="$protected_directory/$package_name"
    /usr/bin/sudo /usr/bin/tee "$protected_package" <"$package" >/dev/null
    verify_package "$protected_package" /usr/bin/sudo
    progress 'Preparing the current service...'
    pause_ratash
    progress "Installing version $version..."
    install_package "$protected_package"
    progress 'Verifying the installation...'
    verify_installation "$version"
    if [ "$resume" = true ]; then
        "$ratash_binary" __resume
        resume=false
    fi
    echo "Ratash $version is installed. Open Ratash in Applications to get started."
}

uninstall_ratash() {
    if ! has_installed_uninstaller; then
        if ! is_installed && ! ratash_artifact_exists; then
            echo 'Ratash is already removed.'
            return
        fi
        fail 'The installed Ratash uninstaller is unavailable. Reinstall Ratash, then uninstall it.'
    fi

    require_desktop_closed
    progress 'Requesting administrator access...'
    acquire_privileges
    if [ -x "$ratash_binary" ]; then
        progress 'Stopping the service...'
        "$ratash_binary" stop --json >/dev/null
    fi
    progress 'Removing the application...'
    run_uninstaller >/dev/null
    echo 'Ratash was removed. Your Profiles and rules were preserved.'
}

main() {
    if [ "$#" -eq 0 ]; then
        action='install'
    else
        action=$1
        shift
    fi
    [ "$#" -eq 0 ] || fail 'Only one lifecycle action is accepted.'

    case "$action" in
        -h | --help)
            usage
            exit 0
            ;;
        install | update | uninstall) ;;
        *)
            usage >&2
            exit 2
            ;;
    esac

    require_macos_user
    trap cleanup 0
    trap 'exit 1' 1 2 15

    case "$action" in
        install|update) install_release "$action" ;;
        uninstall) uninstall_ratash ;;
    esac
}

main "$@"
