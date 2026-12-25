# Publish Ratash from GitHub Actions

Update `VERSION` and run `go generate ./internal/cli` to refresh the manual pages on `main`. Push the branch and matching stable tag together. For example, to publish version 0.3.0 from the current commit, run

```sh
git tag v0.3.0
git push --atomic origin main v0.3.0
```

**Release tag** automatically starts [Release](https://github.com/zoubingwu/ratash/actions/workflows/release.yml) on `main`. Both lightweight and annotated tags work. All packages use the tagged commit, even if the branch advances. A tag outside the main branch history, a version mismatch or an already published release stops the workflow before signing.

Release builds directly from the tagged commit, independently of earlier CI runs and their artifacts. Automatic CI checks formatting and runs the Go, MyGo and desktop IPC suites on Linux. Use **Actions → CI → Run workflow** for the full test, lint, compatibility and benchmark suites.

## Signing and notarization

Keep the GitHub Actions environment named `release` restricted to the `main` branch. It needs the following environment secrets for team `7XHD3254Y2`.

| Secret | Value |
| --- | --- |
| `MACOS_APPLICATION_P12` | Base64-encoded Developer ID Application identity, including its private key |
| `MACOS_INSTALLER_P12` | Base64-encoded Developer ID Installer identity, including its private key |
| `MACOS_P12_PASSWORD` | Shared password protecting the two PKCS#12 files |
| `APPLE_ID` | Apple developer account email |
| `APPLE_APP_SPECIFIC_PASSWORD` | App-specific password dedicated to Ratash notarization |
| `RATASH_UPDATE_KEY` | Base64 Ed25519 signing seed for the public key pinned in `mygo/internal/manifest/public.key`. The previous `NSH_UPDATE_KEY` secret is accepted until it is renamed. |

Use **Run workflow** with `check_only` enabled after rotating credentials. This builds the Apple Silicon inputs, signs the installer in a temporary keychain, checks the manifest signing identity, and checks access to Apple's notary service. It skips submission, uploads of signed artifacts, other platform builds and publication. It also works for a version that is already public.

Keep five additional environments restricted to `main` with no secrets. Set each wait timer to the number of minutes in its name (`notary-3m`, `notary-15m`, `notary-90m`, `notary-360m`, `notary-720m`). Release checks these settings before signing.

## Desktop updates

Each release includes four complete installers. Publish each verified installer under both its versioned name for the signed update manifest and its stable name for README links under `releases/latest/download/`. Keep both copies byte-identical. The build number is `major * 1000000 + minor * 1000 + patch`. Minor and patch must stay below 1000.

Keep `latest.json` version-only for the shell installer and earlier desktops. Each tag supplies `desktop.json` with the version, the native identifier `mygo-v1`, and the installer names, sizes and SHA-256 digests. Desktops through 0.3.0 need one full installation to enable MyGo updates. The detached `desktop.json.sig` covers a fixed Ratash prefix followed by the exact manifest bytes. A signing key rotation requires clients to receive the new trust key before switching signers. Keep the previous package root key offline.

The signed manifest binds Linux and Windows feeds to `runtime` and the macOS feed to `mac_runtime`. Compute the latter with `python3 mygo/build.py --runtime-id darwin/arm64`. Changes to the service, its verification policy or installer require a full package. Keep this fingerprint in sync with privileged dependencies. The first release with bundled helpers requires one full installation for older clients.

Sign the nested CLI and Core before the outer app. The Core signing identifier binds the service fingerprint and Ratash release. On the next Supervisor start, the service authenticates the owner, checks the staged Core against the installed identity and accepts only a newer compatible release. The protected launcher, manuals, completions and shared files stay at the last full installation. Each feed is also published as `update-<platform>.json`. The publish job extracts the signed app from the accepted macOS installer and the desktop executables from the verified Linux and Windows archives. It builds a desktop archive per platform and verifies the previous release's signed manifest and archives before creating compatible deltas. Only a delta that applies successfully and is smaller than the archive is published. The first release with feeds establishes the baseline. Run `./scripts/desktop-feed.sh --check` to check compatibility with the pinned MyGo codecs without signing credentials.

The signer signs each archive and delta's SHA-256 digest with Ed25519. The desktop verifies the chosen download and MyGo verifies it again on quit. A skipped version or failed patch download falls back to the signed desktop archive. If applying a delta fails, the next check requests that archive. A changed system fingerprint or a protected installation that cannot self-update requires the full installer and user consent. Update the fingerprint inputs when adding a new system component.

## Publication and recovery

The Apple Silicon, Linux x64, Linux ARM64 and Windows x64 builds start in parallel. The Apple Silicon job builds the CLI and desktop and fetches the pinned assets without signing credentials. A separate signing runner downloads `macos-inputs` from the same run, signs the installer and submits it to Apple. The runner deletes its signing keychain after packaging. The workflow saves the submitted package, its checksum and the Apple receipt for seven days.

When the desktop builds finish, Release checks the original receipt. If Apple is still processing it, GitHub waits 3, 15, 90, 360 and 720 minutes between successive checks. Waiting does not occupy a runner. Acceptance skips the remaining delays. The stapling job verifies the original checksum, source revision and Apple acceptance again before stapling.

Release checks Developer ID signatures, hardened runtime, trusted timestamps, version, source revision, architecture, stapling and Gatekeeper. The publish job verifies all four packages and their SHA-256 files, attaches the installer script, contracts, Geo data manifest and GPL sources, then matches every draft asset digest before publishing to GitHub Releases.

If the last check still reports a pending submission, select **Re-run failed jobs** on the same Release run after acceptance. This reuses the saved package and submission ID and shortens the final timer to three minutes. For a rejection, inspect the Apple log using the ID from `macos-receipt/receipt.json` and correct the build before submitting again. A publication retry can reuse a draft for the same commit. Moving or deleting the tag blocks publication.

If dispatch failed before submission, use `./scripts/release.sh v0.3.0` or select **Run workflow** on `main` and supply the existing tag. Leave `revision` blank for manual retries.

If the workflow itself needed a fix after submission, run the corrected workflow on `main` with the original `tag` and the failed run ID in `resume_run`. The original run must have started on main at the tagged commit and still have all five artifacts, including the receipt and submitted installer. This reuses the builds and Apple submission. The installer manifest is signed again after verification. The workflow checks the original receipt with Apple before stapling and publishing.
