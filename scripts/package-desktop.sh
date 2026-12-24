#!/usr/bin/env bash
# Native Linux desktop archive.
set -euo pipefail
umask 022
cd "$(dirname "$0")/.."
version=$(cat VERSION)
core_version=v1.19.35
manifest="fixtures/mihomo/$core_version/geodata-manifest.json"
case "$(go env GOHOSTOS)/$(go env GOHOSTARCH)" in
    linux/amd64)
        arch=amd64
        target=x86_64-unknown-linux-gnu
        core_file="mihomo-linux-amd64-compatible-$core_version.gz"
        core_hash=798912cbd19709af3851cfa774870c60750f6475d78dbf3379b56c68cd81ed6f ;;
    linux/arm64)
        arch=arm64
        target=aarch64-unknown-linux-gnu
        core_file="mihomo-linux-arm64-$core_version.gz"
        core_hash=c905e5b269be631c0b0335ea23e26693d168f01ffc6bedcd818f6e7fa86fcf94 ;;
    *) echo "Use an x86-64 or arm64 Linux host." >&2; exit 2 ;;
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

CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go build -mod=readonly -trimpath -buildvcs=false \
    -ldflags='-s -w -buildid=' -o "$out/ratash" ./cmd/ratash
python3 mygo/build.py "linux/$arch"
install -Dm 0755 "target/mygo/linux-$arch/Ratash" "$out/desktop/Ratash"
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
install -Dm 0644 skills/ratash/SKILL.md "$out/skills/ratash/SKILL.md"
install -Dm 0644 skills/ratash/agents/openai.yaml "$out/skills/ratash/agents/openai.yaml"
cp packaging/linux/* "$out/"
chmod -R u=rwX,go=rX "$out"
chmod 0755 "$out/ratash" "$out/ratash-mihomo" "$out/desktop/Ratash" "$out/install.sh"
uname -m >"$out/architecture"
(cd "$out" && find . -type f ! -name SHA256SUMS -print0 | sort -z | xargs -0 sha256sum >SHA256SUMS)
tar -czf "dist/$name.tar.gz" -C "$work" "$name"
(cd dist && sha256sum "$name.tar.gz" >"$name.tar.gz.sha256")
