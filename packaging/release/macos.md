# Publish Ratash from GitHub Actions

Push the version bump and both Rust lockfiles to `main`. Open [Release](https://github.com/zoubingwu/ratash/actions/workflows/release.yml), select **Run workflow**, choose `main` and leave `check_only` unchecked. The optional `./scripts/release.sh` dispatches the same workflow from any machine with authenticated GitHub CLI access.

Release waits for the push CI run at the selected commit. CI retains its Apple Silicon build inputs for seven days. If they have expired, rerun the CI workflow at that commit before starting Release.

## Signing and notarization

Keep the GitHub Actions environment named `release` restricted to the `main` branch. It needs the following environment secrets for team `7XHD3254Y2`.

| Secret | Value |
| --- | --- |
| `MACOS_APPLICATION_P12` | Base64-encoded Developer ID Application identity, including its private key |
| `MACOS_INSTALLER_P12` | Base64-encoded Developer ID Installer identity, including its private key |
| `MACOS_P12_PASSWORD` | Shared password protecting the two PKCS#12 files |
| `APPLE_ID` | Apple developer account email |
| `APPLE_APP_SPECIFIC_PASSWORD` | App-specific password dedicated to Ratash notarization |

Use **Run workflow** with `check_only` enabled after rotating credentials. This signs the installer in a temporary keychain and checks access to Apple's notary service. It skips submission, artifact uploads, other platform builds and publication. It also works for a version that is already public.

## Publication and recovery

Linux x64, Linux ARM64 and Windows x64 build unsigned while the macOS runner signs and submits the installer. The runner deletes its signing keychain after packaging. The workflow saves the submitted package, its checksum and the Apple receipt together for seven days. Once the desktop builds finish, a fresh macOS runner resumes the submission and staples the ticket only after Apple accepts it.

Release checks Developer ID signatures, hardened runtime, trusted timestamps, version, source revision, architecture, stapling and Gatekeeper. The publish job verifies all four packages and their SHA-256 files, attaches the installer script, contracts, Geo data manifest and GPL sources, then matches every draft asset digest before publishing to GitHub Releases.

If Apple is still processing the package after the 15-minute wait, select **Re-run failed jobs** on the same run to reuse the package and submission ID. For a rejection, inspect the Apple log for that ID and correct the build before submitting again. A publication retry can reuse a draft for the same commit. An existing version tag prevents a new release.
