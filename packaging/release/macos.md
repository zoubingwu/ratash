# macOS release

Push the version bump to `main` and wait for the CI run to succeed. CI archives the production CLI, Ratash.app, pinned Mihomo archive, Geo data and licenses on each native runner for seven days. Only pushes to `main` produce signing inputs.

On the signing Mac, use a clean checkout at that commit, Xcode, `jq`, and GitHub CLI with repository write access. The login keychain needs both Developer ID Application and Developer ID Installer for team `7XHD3254Y2`. Use `xcrun notarytool store-credentials` to configure a keychain profile for the same team if needed. Keep signing keys and Apple credentials on the Mac.

```sh
unset GITHUB_TOKEN
revision=$(git rev-parse HEAD)
version=$(sed -n 's/^version = "\([^"]*\)"/\1/p' Cargo.toml | head -1)
run=$(gh run list --workflow ci.yml --branch main --event push --commit "$revision" \
    --status success --limit 1 --json databaseId --jq '.[0].databaseId')
RATASH_NOTARY_PROFILE=Ratash ./scripts/sign-release-macos.sh "$run"
```

Set `RATASH_NOTARY_PROFILE` to the local profile name. The script submits both signed packages before waiting for Apple. If the wait times out, rerun the same command with the same run ID. The submitted files and JSON receipts remain under `target/signing/<commit>/<run>/`. For a rejected submission, inspect `xcrun notarytool log <id> --keychain-profile Ratash` and correct the build before submitting again.

After both packages pass verification, create a draft for that commit and start Release while `main` still points to it.

```sh
gh release create "v$version" --draft --target "$revision" --title "Ratash $version" \
    --generate-notes "target/signing/$revision/$run/packages/"*.pkg
gh workflow run release.yml --ref main
```

Release rechecks the signed revision, package identity and version, both architectures, trusted timestamps, hardened runtime, stapled tickets and Gatekeeper. It generates SHA-256 files from the final packages, adds the installer script, contracts and corresponding GPL sources, and matches all draft asset digests before publication. The GitHub release creates the version tag. The [R2 mirror](cloudflare-r2.md) receives the verified packages after publication. If mirroring fails, rerun the failed job with the same artifacts.
