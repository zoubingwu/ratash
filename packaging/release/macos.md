# Publish Ratash from GitHub Actions

Commit the version bump and both Rust lockfiles on `main`. Push the branch and matching stable tag together. For example, to publish version 0.2.1 from the current commit, run

```sh
git tag v0.2.1
git push --atomic origin main v0.2.1
```

**Release tag** automatically starts [Release](https://github.com/zoubingwu/ratash/actions/workflows/release.yml) on `main`. Both lightweight and annotated tags work. All packages use the tagged commit, even if the branch advances. A tag outside the main branch history, a version mismatch or an already published release stops the workflow before signing.

Release builds directly from the tagged commit, independently of earlier CI runs and their artifacts. Automatic CI runs a Linux `cargo check --locked --all-targets` for changes to the root Rust package. Use **Actions → CI → Run workflow** for the full test, lint, compatibility and benchmark suites.

## Signing and notarization

Keep the GitHub Actions environment named `release` restricted to the `main` branch. It needs the following environment secrets for team `7XHD3254Y2`.

| Secret | Value |
| --- | --- |
| `MACOS_APPLICATION_P12` | Base64-encoded Developer ID Application identity, including its private key |
| `MACOS_INSTALLER_P12` | Base64-encoded Developer ID Installer identity, including its private key |
| `MACOS_P12_PASSWORD` | Shared password protecting the two PKCS#12 files |
| `APPLE_ID` | Apple developer account email |
| `APPLE_APP_SPECIFIC_PASSWORD` | App-specific password dedicated to Ratash notarization |
| `NSH_RELEASE_KEY` | NSH UI package signing key |
| `NSH_RELEASE_CERT` | Root certificate for the release key scoped to `io.ratash.desktop` |
| `NSH_UPDATE_KEY` | NSH manifest signing key matching the public key in `gui/nsh.json` |

Use **Run workflow** with `check_only` enabled after rotating credentials. This builds the Apple Silicon inputs, signs the installer in a temporary keychain, signs the UI package and manifest, and checks access to Apple's notary service. It skips submission, uploads of signed artifacts, other platform builds and publication. It also works for a version that is already public.

Keep five additional environments restricted to `main` with no secrets. Set each wait timer to the number of minutes in its name (`notary-3m`, `notary-15m`, `notary-90m`, `notary-360m`, `notary-720m`). Release checks these settings before signing.

## Desktop updates

Each release includes complete installers plus a signed NSH UI package. The build number is `major * 1000000 + minor * 1000 + patch`. Minor and patch must stay below 1000. Keep the fingerprint inputs in `scripts/desktop-build.py` aligned with changes to native packaging. A version bump alone must not change the fingerprint.

The app reads `releases/latest/download/latest.json` and fetches `desktop.json` from the specific newer tag for installer sizes, SHA-256 hashes and the native fingerprint. A matching fingerprint selects the signed `ratash-ui-<fingerprint>.json` package. NSH resolves its signature at the sibling `latest.json.sig`, even for a custom manifest filename. Keep the separate version-only `latest.json` for existing shell installers. The desktop falls back to the full archive for an incompatible native host. Signature verification errors stop the update.

Keep the root private key offline. Renew the release certificate before its expiration with `nsh certify` for `io.ratash.desktop` and replace `NSH_RELEASE_CERT`. A replacement manifest key or trust root requires a full release.

## Publication and recovery

The Apple Silicon, Linux x64, Linux ARM64 and Windows x64 builds start alongside the signed UI update. The Apple Silicon job builds the CLI and desktop and fetches the pinned assets without signing credentials. A separate signing runner downloads `macos-inputs` from the same run, signs the installer and submits it to Apple. The runner deletes its signing keychain after packaging. The workflow saves the submitted package, its checksum and the Apple receipt for seven days.

When the desktop builds finish, Release checks the original receipt. If Apple is still processing it, GitHub waits 3, 15, 90, 360 and 720 minutes between successive checks. Waiting does not occupy a runner. Acceptance skips the remaining delays. The stapling job verifies the original checksum, source revision and Apple acceptance again before stapling.

Release checks Developer ID signatures, hardened runtime, trusted timestamps, version, source revision, architecture, stapling and Gatekeeper. The publish job verifies all four packages and their SHA-256 files, attaches the installer script, contracts, Geo data manifest and GPL sources, then matches every draft asset digest before publishing to GitHub Releases.

If the last check still reports a pending submission, select **Re-run failed jobs** on the same Release run after acceptance. This reuses the saved package and submission ID and shortens the final timer to three minutes. For a rejection, inspect the Apple log using the ID from `macos-receipt/receipt.json` and correct the build before submitting again. A publication retry can reuse a draft for the same commit. Moving or deleting the tag blocks publication.

If dispatch failed before submission, use `./scripts/release.sh v0.2.1` or select **Run workflow** on `main` and supply the existing tag. Leave `revision` blank for manual retries.

If the workflow itself needed a fix after submission, run the corrected workflow on `main` with the original `tag` and the failed run ID in `resume_run`. The original run must have started on main at the tagged commit and still have all six artifacts, including the receipt and submitted installer. This skips building, signing and submitting again. The workflow checks the original receipt with Apple before stapling and publishing.
