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

In the repository's **Actions** tab, select **Package pshell** and run the workflow on the branch you want to build. Pushing a version tag also starts it. The tag must match the version in `viva.toml`.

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

## GitHub draft

Write release notes in `docs/releases/<version>.md`. The notes must include one line in the form `Built against vivaui/viva` followed by the full commit SHA in backticks and a period. Keep the versions in `viva.toml` and `internal/update/update.go` in sync. Review the checks for the exact release commit before tagging.

Build each platform from the same pshell and Viva commits. With release access, use `--upload v<version> --notes docs/releases/<version>.md` to add the packages to a draft. The default GitHub repository is `aimdotsh/pshell`. In GitHub Actions, the workflow repository supplies the target.

After all platforms have uploaded their assets, run `--sums v<version> --expect-viva <sha>` to validate the full set and add the combined manifest. Run `--verify v<version> --expect-viva <sha>` before publishing the draft. pshell users install updates by downloading a package from GitHub Releases.

## Website and download checks

Use the latest stable GitHub release for the default download cards. Keep pre-releases labelled in both changelogs. Exclude withdrawn packages from the mirror and its checksum list. Compare each mirrored file with the corresponding GitHub asset digest before deployment.

```sh
mkdir -p tmp
gh release view --json tagName,isDraft,isPrerelease,assets > tmp/website-release.json
node scripts/check-website-downloads.mjs tmp/website-release.json
node scripts/sync-website-chrome.mjs --check
(cd website/downloads && shasum -a 256 -c SHA256SUMS)
```

### Move the website to pshell.app

1. Keep the current domain serving the site. Bind `pshell.app` to the existing [EdgeOne Pages project](https://edgeone.cloud.tencent.com/pages/document/175191784523485184), use the DNS records assigned to the new domain, and wait for valid DNSSEC and HTTPS.
2. From the checkout deployed to both domains, run `node scripts/check-website-origin.mjs`. This reads the home page, all six localized pages and the mirrored checksum list without accepting redirects.
3. After the check succeeds, change `aboutSiteURL` in `internal/workbench/settings_about.go` and the website links in both READMEs together. Keep the original domain available to installed clients. Verify legacy paths, query strings and download checksums before enabling any redirect.
