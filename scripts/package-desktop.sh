#!/usr/bin/env bash
# Native Linux desktop archive.
set -euo pipefail
umask 022
cd "$(dirname "$0")/.."
version=$(sed -n 's/^version = "\([^"]*\)"/\1/p' Cargo.toml | head -1)
nsh_version=0.10.1
core_version=v1.19.28
manifest="fixtures/mihomo/$core_version/geodata-manifest.json"
target=$(rustc -vV | awk '/^host:/ {print $2}')
case "$target" in
    x86_64-unknown-linux-gnu)
        os=linux
        nsh_file=nsh-linux-x86_64.tar.gz
        nsh_hash=2db39dbf996459f477d34d7ab95e730ec4af1902965fd0b6cb9ea34bc1a18ed6
        core_file="mihomo-linux-amd64-compatible-$core_version.gz"
        core_hash=70d01cfb8cb7bf7a92fd1af16cb4b9553d90bb4eecde3b5c4849103e27c80ddb ;;
    aarch64-unknown-linux-gnu)
        os=linux
        nsh_file=nsh-linux-arm64.tar.gz
        nsh_hash=5930aa77a4ad1d809f06dabf4dafd65f474e6ac0e751d51923c14e68a4e3acbf
        core_file="mihomo-linux-arm64-$core_version.gz"
        core_hash=2474450cd1c41dfa53036a54a4e85579f493d3af524d86c3d4b8e2b240b56cd2 ;;
    *) echo "Unsupported desktop target: $target" >&2; exit 2 ;;
esac
mkdir -p target/tools dist
work=$(mktemp -d "$PWD/target/desktop.XXXXXX")
trap 'rm -rf -- "$work"' EXIT
name="ratash-$version-$target"
out="$work/$name"
mkdir -p "$work/geodata" "$out/geodata" "$out/licenses"

download() {
    curl -fsSL --proto '=https' --proto-redir '=https' --tlsv1.2 --retry 3 "$1" -o "$2"
}

fetch() {
    local url=$1 file=$2 digest=$3
    if [[ -f "$file" && "$(sha256sum <"$file" | cut -d' ' -f1)" == "$digest" ]]; then return; fi
    download "$url" "$file.tmp"
    [[ "$(sha256sum <"$file.tmp" | cut -d' ' -f1)" == "$digest" ]] || {
        echo "SHA-256 mismatch for $file" >&2; exit 1
    }
    mv "$file.tmp" "$file"
}

tool="target/tools/$nsh_version-$nsh_file"
fetch "https://github.com/longbridge/nsh/releases/download/v$nsh_version/$nsh_file" "$tool" "$nsh_hash"
tar -xzf "$tool" -C "$work"
cargo build --locked --release --bin ratash
cp "${CARGO_TARGET_DIR:-target}/release/ratash" "$out/"
metadata=$(python3 scripts/desktop-build.py)
export RATASH_NATIVE_ID=${metadata#* }
CARGO_PROFILE_RUNNER_OPT_LEVEL=s CARGO_PROFILE_RUNNER_LTO=off CARGO_PROFILE_RUNNER_CODEGEN_UNITS=8 \
    "$work/nsh/bin/nsh" package gui --target "$os" \
    --build "${metadata%% *}" --app-version "$version" --icon "$PWD/gui/assets/ratash.svg" --out "$work/gui"
mv "$work/gui/Ratash" "$out/desktop"
fetch "https://github.com/MetaCubeX/mihomo/releases/download/$core_version/$core_file" \
    "target/tools/$core_file" "$core_hash"
gzip -dc "target/tools/$core_file" >"$out/ratash-mihomo"
chmod 755 "$out/ratash-mihomo"

jq -e --arg core "$core_version" '.core_version == $core and (.assets | length) == 4' "$manifest" >/dev/null
while read -r file url bytes digest; do
    fetch "$url" "$work/geodata/$file" "$digest"
    [[ "$(wc -c <"$work/geodata/$file")" -eq "$bytes" ]]
done < <(jq -r '.assets[] | [.file_name, .url, .size, .sha256] | @tsv' "$manifest")
source_commit=$(jq -er '.source_commit' "$manifest")
download "https://raw.githubusercontent.com/MetaCubeX/mihomo/$core_version/LICENSE" "$out/licenses/Mihomo-GPL-3.0.txt"
download "https://raw.githubusercontent.com/MetaCubeX/meta-rules-dat/$source_commit/LICENSE" "$out/licenses/MetaCubeX-meta-rules-dat-GPL-3.0.txt"
cp "$manifest" packaging/macos/GeoData-NOTICE.txt "$out/licenses/"
./scripts/validate-pinned-mihomo-geodata.sh "$out/ratash-mihomo" "$work/geodata"
install -m 0644 "$work/geodata/Country.mmdb" "$work/geodata/GeoSite.dat" "$out/geodata/"
cp packaging/linux/* "$out/"
chmod -R u=rwX,go=rX "$out"
chmod 0755 "$out/ratash" "$out/ratash-mihomo" "$out/desktop/Ratash" "$out/install.sh"
uname -m >"$out/architecture"
(cd "$out" && find . -type f ! -name SHA256SUMS -print0 | sort -z | xargs -0 sha256sum >SHA256SUMS)
tar -czf "dist/$name.tar.gz" -C "$work" "$name"
(cd dist && sha256sum "$name.tar.gz" >"$name.tar.gz.sha256")
