#!/usr/bin/env bash
set -euo pipefail
unset GITHUB_TOKEN GH_TOKEN
export GH_REPO=zoubingwu/ratash
cd "$(dirname "$0")/.."

fail() { echo "$*" >&2; exit 1; }
[[ $# == 0 ]] || fail 'Usage: scripts/release.sh'
revision=$(git rev-parse HEAD)
version=$(sed -n 's/^version = "\([^"]*\)"/\1/p' Cargo.toml | head -1)
[[ "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || fail 'Expected a stable Cargo version.'
tag="v$version"
package="ratash-$version-aarch64-apple-darwin.pkg"

check_source() {
    [[ "$(git rev-parse HEAD)" == "$revision" && -z "$(git status --porcelain)" ]] ||
        fail 'Release from a clean checkout of the same commit.'
    [[ "$(gh api "repos/$GH_REPO/commits/main" --jq .sha)" == "$revision" ]] ||
        fail 'The release commit must be at the tip of main.'
}

check_source
draft=$(gh api --paginate "repos/$GH_REPO/releases?per_page=100" |
    jq -c --arg tag "$tag" '.[] | select(.tag_name == $tag)')
if [[ -n "$draft" ]]; then
    jq -e --arg sha "$revision" '.draft and (.prerelease | not) and .target_commitish == $sha' \
        <<<"$draft" >/dev/null || fail "$tag is already published or belongs to another release."
fi

if [[ -z "$draft" ]] || ! jq -e --arg pkg "$package" \
    'any(.assets[]; .name == $pkg and .state == "uploaded")' <<<"$draft" >/dev/null; then
    : "${RATASH_NOTARY_PROFILE:?Set RATASH_NOTARY_PROFILE to a notarytool keychain profile.}"
    run=$(gh run list --workflow ci.yml --event push --branch main --commit "$revision" \
        --limit 1 --json databaseId --jq '.[0].databaseId // empty')
    [[ -n "$run" ]] || fail 'No main CI run found for this commit.'
    gh run watch "$run" --compact --exit-status --interval 15
    check_source
    ./scripts/sign-release-macos.sh "$run"
    check_source
    installer="target/signing/$revision/$run/packages/$package"
    if [[ -z "$draft" ]]; then
        gh release create "$tag" "$installer" --draft --target "$revision" --title "Ratash $version" \
            --generate-notes --notes "The Apple silicon installer is signed and notarized. Linux (x64 and ARM64) and Windows (x64) are unsigned previews. [Installation instructions](https://github.com/$GH_REPO/blob/$revision/README.md#install-on-macos)"
    else
        gh release upload "$tag" "$installer"
    fi
fi

check_source
gh workflow run release.yml --ref main
