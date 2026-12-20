# Publish all platforms from the signing Mac

Push the version bump and updated lockfiles to `main`. CI archives the Apple Silicon CLI, Ratash.app, pinned Mihomo archive, Geo data and licenses for seven days. Only pushes to `main` produce signing inputs. Publication requires an explicit release.

On the signing Mac, use a clean checkout at that commit, Xcode, `jq`, and GitHub CLI with repository write access. The login keychain needs both Developer ID Application and Developer ID Installer for team `7XHD3254Y2`. Use `xcrun notarytool store-credentials` to configure a keychain profile for the same team if needed. Keep signing keys and Apple credentials on the Mac.

Once CI starts, run the following command with your local keychain profile name.

```sh
RATASH_NOTARY_PROFILE=Ratash ./scripts/release.sh
```

The script waits for CI, signs and notarizes the Apple Silicon package, creates a draft at that commit and starts the Release workflow. Keep `main` at the release commit until the workflow starts.

Release checks the signed revision, package identity and version, arm64 architecture, trusted timestamps, hardened runtime, stapled ticket and Gatekeeper. It then builds unsigned Linux x64, Linux ARM64 and Windows x64 packages in parallel at the same revision. Publication requires all four packages and their SHA-256 files. The workflow also checks the installer script, contracts, corresponding GPL sources and latest version manifest against GitHub's draft asset digests before making the release public.

## Retry

- If Apple takes longer than 15 minutes, rerun the command at the same commit. The submitted package and receipt remain under `target/signing/<commit>/<run>/`. For a rejection, inspect `xcrun notarytool log <id> --keychain-profile Ratash` before correcting the build.
- If a GitHub job fails, rerun the failed jobs in Release. The draft stays private. Running the command again reuses an uploaded installer from the same draft and starts a new workflow. A published version cannot be reused.
- To build unsigned previews without publishing, run Desktop builds manually.
