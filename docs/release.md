# Releasing pshell

`tools/release.sh` builds a committed pshell revision in a temporary clone. It uses the Viva commit pinned by that revision's Go test workflow. Each local build writes and verifies `SHA256SUMS` for the platforms it built.

## Feature versions

Increment the last version component by one when adding a feature. Keep at least two digits in that component, as in `v0.5.01` to `v0.5.02`. Set the same version without the leading `v` in `viva.toml` and `internal/update/update.go`. Add the feature to `docs/releases/<version>.md` and the website changelog. Update the homepage and user guide when the feature changes what users see or do. Label a local build as a preview and update public download links once the matching assets are available in GitHub Releases.

## Local packages

Install the platform build tools described in the README. macOS packages require macOS and the Xcode Command Line Tools. Windows installers require an executable `makensis`, version 3.10 or later for ARM64. The Windows portable archive includes the matching ConPTY files.

Keep a Viva Git checkout at `../viva`. The release script reads the exact pin from `.github/workflows/tests.yml`. If that commit is absent, fetch it in the Viva checkout. Use `--viva-dir` to point to another checkout.

```sh
tools/release.sh --platforms mac,linux --out build/release-0.4.41 --no-sign
tools/release.sh --check-dir build/release-0.4.41 --version 0.4.41 --platforms mac,linux
```

Use a separate output directory for each platform selection. Omit `--platforms` on the check to verify the full release matrix. Use `--ref` to build a particular commit. The version comes from that commit's `viva.toml`.

| Platform | Architectures | Files |
| --- | --- | --- |
| macOS | ARM64, AMD64 | DMG and ZIP containing `pshell.app` |
| Linux | ARM64, AMD64 | `tar.gz`, DEB, PKGBUILD and SRCINFO |
| Windows | ARM64, AMD64 | NSIS installer and portable ZIP |

The Windows ZIP contains `pshell.exe`, `conpty/` and `pshell-data/`. Keep the data folder when replacing the program. The Linux PKGBUILD references the versioned asset in the pshell GitHub repository.

### macOS signing and verification

When no Apple identity or certificate is configured, or when using `--no-sign`, pshell asks Viva to sign the whole app ad hoc before creating the ZIP and DMG. This seals the executable, Info.plist and resources. It provides no publisher identity or Apple notarization. Gatekeeper can still block a downloaded build.

The release script extracts the ZIP and mounts the DMG read-only. It verifies each app signature, bundle ID, version and CPU architecture and compares the two executables before copying either archive. Run the same check on an existing pair with `bash tools/verify_macos_package.sh build/release-0.5.17 0.5.17 arm64 0`. For a Developer ID release, use `tools/release.sh --platforms mac --notarize` with the Apple credentials below. The final verifier argument is then `1`, which also requires stapled tickets and Gatekeeper acceptance. For existing archives, pass `--notarize` to `--check-dir`, `--verify` or `--sums` on macOS to require tickets and Gatekeeper acceptance for both architectures. These modes otherwise check only the release file set, checksums and any supplied signature manifest. Run `bash tools/release_test.sh` on macOS to exercise valid and damaged test packages.

For signed builds, configure platform signing in Viva. This is separate from the optional `SIGNATURES` manifest. If you generate that manifest with a release key, supply its associated public key with `--pubkey` for verification.

## GitHub Actions packages

In the repository's **Actions** tab, select **Package pshell** and run the workflow on the branch you want to build. Manual runs only build artifacts. Pushing a version tag starts a **public release**, as described below.

Download the macOS, Windows and Linux packages from the run's **Artifacts** section. Each platform archive includes its own `SHA256SUMS`. These builds use the same Viva pin as the Go tests. Manual builds use an ad hoc signature for macOS and skip Windows publisher signing. Tagged builds use the following optional signing controls.

- Set the repository variable `PSHELL_SIGN_MACOS` to `true` for Developer ID signing and notarization. Configure the secrets `APPLE_CERTIFICATE` (base64 PKCS#12), `APPLE_CERTIFICATE_PASSWORD`, `APPLE_ID`, `APPLE_PASSWORD` (app-specific password) and `APPLE_TEAM_ID`.
- Set `PSHELL_SIGN_WINDOWS` to `true` for Authenticode signing. Configure the secrets `WINDOWS_CERTIFICATE` (base64 PFX), `WINDOWS_CERTIFICATE_PASSWORD` and `WINDOWS_TIMESTAMP_URL`.
- Restrict creation of version tags to trusted release maintainers. Enabled signing fails on missing inputs. The packaging step receives only the credentials for its platform. Verify the actual signatures and notarization before describing a release as signed.

### Verify a tagged build

The provenance job checks all three archives and creates [GitHub artifact attestations](https://docs.github.com/en/actions/how-tos/secure-your-work/use-artifact-attestations/use-artifact-attestations) for the packages and the sorted combined `SHA256SUMS`. The manifest is also available in the run's `verified-checksums-<tag>` artifact. Keep those bytes unchanged when copying the manifest to the website. Older builds have no retroactive attestation.

For a future tagged build, set `tag` to the expected version and verify the manifest with GitHub CLI. Run the last command in a directory containing the full package set. For a single download, compare its SHA-256 with the matching line in the verified manifest.

```sh
tag=v0.5.14
gh attestation verify SHA256SUMS --repo aimdotsh/pshell \
  --signer-workflow aimdotsh/pshell/.github/workflows/package.yml \
  --source-ref "refs/tags/$tag"
shasum -a 256 -c SHA256SUMS
```

This verifies the build workflow and file digests. Platform signing and Apple notarization are separate checks.

## Automated release

1. Update `viva.toml`, `internal/update/update.go` and `docs/releases/<version>.md`. Include exactly one line with the pinned Viva commit, following the previous notes. Add bilingual summaries in `docs/releases/<version>.json` using the v0.5.17 example. Supported categories are `feat`, `fix`, `perf` and `sec`.
2. Merge to main and verify Go tests for the release commit. Push a fresh `vX.Y.Z` tag on that commit only when ready to release. Do not move an existing release tag.
3. **Package pshell** builds all three platforms and attests the files. It rechecks the tag against main, versions, notes and checksums before creating a draft. It uploads missing files only, compares every GitHub asset digest, then publishes the stable release. Conflicting assets, a public release or a preview draft stop publication. After a transient error, rerun the failed job with the original artifacts.
4. The final job invokes **Sync website downloads** directly. The same workflow also handles external GitHub publications and can be run manually from main to repair a failed site sync without rebuilding. The bot commits only the website to main. If main advances during the push, rerun the site sync.

The default download follows GitHub Latest. The site mirrors the three most recently published version tags, including labelled previews. Older downloads go to GitHub Releases. The Mac packages for v0.5.14 through v0.5.16 are withdrawn. Their local checksum lists omit the withdrawn files. Unfiltered releases keep the original manifest bytes.

## Website verification

Run from a clean checkout. The sync command regenerates pages and replaces the contents of `website/downloads` after checking the release matrix. It does not push changes.

```sh
mkdir -p tmp
node scripts/sync-downloads.mjs
gh release view --json tagName,isDraft,isPrerelease,assets > tmp/website-release.json
node scripts/check-website-downloads.mjs tmp/website-release.json
node scripts/sync-website-chrome.mjs --check
```

After Pages deploys main, run `node scripts/check-website-origin.mjs` to verify HTTPS on [pshell.app](https://pshell.app/), the localized pages and the published checksum list. Keep the legacy host available for installed clients.

### Container registry

After publication the tagged workflow runs the Docker browser checks on native
amd64 and arm64 runners. Only the registry job can write packages. It publishes
the two tested images to `ghcr.io/aimdotsh/pshell` under the Git tag, numeric
version and (for the current stable release) `latest`. Pull requests and manual
Docker tests never publish. Confirm the first package is public and check the
manifest and both architecture digests without credentials.
