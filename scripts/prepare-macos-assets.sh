#!/bin/sh
set -eu

[ "$#" -eq 2 ] || { echo 'usage: prepare-macos-assets.sh TARGET DIRECTORY' >&2; exit 2; }
target=$1
work_dir=$2
project_root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
case "$target" in
    aarch64-apple-darwin|x86_64-apple-darwin) ;;
    *) echo 'Unsupported Mac architecture.' >&2; exit 2 ;;
esac
mkdir -p "$work_dir"
contract="$project_root/packaging/macos/package-contract-v1.json"
url=$(jq -r ".targets[\"$target\"].url" "$contract")
expected=$(jq -r ".targets[\"$target\"].sha256" "$contract")
curl --fail --silent --show-error --retry 3 --location --proto '=https' --proto-redir '=https' --tlsv1.2 \
    "$url" --output "$work_dir/mihomo.gz"
actual=$(/usr/bin/shasum -a 256 "$work_dir/mihomo.gz" | /usr/bin/awk '{print $1}')
[ "$actual" = "$expected" ] || {
    echo 'The downloaded Mihomo archive failed SHA-256 verification.' >&2
    exit 1
}
/usr/bin/gzip -dc "$work_dir/mihomo.gz" >"$work_dir/mihomo"
/bin/chmod 0755 "$work_dir/mihomo"

curl --fail --silent --show-error --retry 3 --location --proto '=https' --proto-redir '=https' --tlsv1.2 \
    'https://raw.githubusercontent.com/MetaCubeX/mihomo/v1.19.28/LICENSE' \
    --output "$work_dir/Mihomo-GPL-3.0.txt"

geodata_manifest="$project_root/fixtures/mihomo/v1.19.28/geodata-manifest.json"
geodata_directory="$work_dir/geodata"
/bin/mkdir -p "$geodata_directory"
[ "$(jq -r '.assets | length' "$geodata_manifest")" = '4' ] || {
    echo 'The Geo data manifest must contain exactly four assets.' >&2
    exit 1
}
index=0
while [ "$index" -lt 4 ]; do
    file_name=$(jq -r ".assets[$index].file_name" "$geodata_manifest")
    asset_url=$(jq -r ".assets[$index].url" "$geodata_manifest")
    expected_size=$(jq -r ".assets[$index].size" "$geodata_manifest")
    expected_sha256=$(jq -r ".assets[$index].sha256" "$geodata_manifest")
    destination="$geodata_directory/$file_name"
    curl --fail --silent --show-error --retry 3 --location --proto '=https' --proto-redir '=https' --tlsv1.2 \
        "$asset_url" --output "$destination"
    actual_size=$(/usr/bin/wc -c <"$destination" | /usr/bin/awk '{print $1}')
    [ "$actual_size" = "$expected_size" ] || {
        echo "The downloaded Geo data asset $file_name failed size verification." >&2
        exit 1
    }
    actual_sha256=$(/usr/bin/shasum -a 256 "$destination" | /usr/bin/awk '{print $1}')
    [ "$actual_sha256" = "$expected_sha256" ] || {
        echo "The downloaded Geo data asset $file_name failed SHA-256 verification." >&2
        exit 1
    }
    index=$((index + 1))
done

"$project_root/scripts/validate-pinned-mihomo-geodata.sh" \
    "$work_dir/mihomo" \
    "$geodata_directory"

source_commit=$(jq -r '.source_commit' "$geodata_manifest")
curl --fail --silent --show-error --retry 3 --location --proto '=https' --proto-redir '=https' --tlsv1.2 \
    "https://raw.githubusercontent.com/MetaCubeX/meta-rules-dat/$source_commit/LICENSE" \
    --output "$work_dir/MetaCubeX-meta-rules-dat-GPL-3.0.txt"
