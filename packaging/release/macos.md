# macOS release

Push the version bump to `main` and wait for the CI run to succeed. CI archives the Apple Silicon CLI, Ratash.app, pinned Mihomo archive, Geo data and licenses for seven days. Only pushes to `main` produce signing inputs.

On the signing Mac, use a clean checkout at that commit, Xcode, `jq`, and GitHub CLI with repository write access. The login keychain needs both Developer ID Application and Developer ID Installer for team `7XHD3254Y2`. Use `xcrun notarytool store-credentials` to configure a keychain profile for the same team if needed. Keep signing keys and Apple credentials on the Mac.

```sh
unset GITHUB_TOKEN
revision=$(git rev-parse HEAD)
version=$(sed -n 's/^version = "\([^"]*\)"/\1/p' Cargo.toml | head -1)
run=$(gh run list --workflow ci.yml --branch main --event push --commit "$revision" \
    --status success --limit 1 --json databaseId --jq '.[0].databaseId')
RATASH_NOTARY_PROFILE=Ratash ./scripts/sign-release-macos.sh "$run"
```

Set `RATASH_NOTARY_PROFILE` to the local profile name. The script submits the signed installer and waits for Apple. If the wait times out, rerun the same command with the same run ID. The submitted file and JSON receipt remain under `target/signing/<commit>/<run>/`. For a rejected submission, inspect `xcrun notarytool log <id> --keychain-profile Ratash` and correct the build before submitting again.

After the installer passes verification, create a draft for that commit and start Release while `main` still points to it.

```sh
gh release create "v$version" --draft --target "$revision" --title "Ratash $version" \
    --generate-notes "target/signing/$revision/$run/packages/ratash-$version-aarch64-apple-darwin.pkg"
gh workflow run release.yml --ref main
```

Release rechecks the signed revision, package identity and version, arm64 architecture, trusted timestamps, hardened runtime, stapled ticket and Gatekeeper. It generates a SHA-256 file from the final package, adds the installer script, contracts and corresponding GPL sources, and matches all draft asset digests before publication. The GitHub release creates the version tag. The installer reads the version from `releases/latest/download/latest.json` on GitHub and downloads that exact version.
