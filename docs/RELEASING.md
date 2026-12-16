# Making a release

Everything is built on a Mac. One command makes all the files:

```sh
make release VERSION=1.0.0
```

It refuses to run with uncommitted changes or a version that is not `X.Y.Z` or `X.Y.Z-suffix` (such as `1.0.0-beta`). The files land in `dist/1.0.0/`:

| File | What it is |
|---|---|
| `NewsDesk-1.0.0-mac.dmg` | Mac app (Apple silicon and Intel in one), with an Applications shortcut |
| `NewsDesk-1.0.0-windows-setup.exe` | Windows installer for the current user; picks x64 or ARM64 |
| `NewsDesk-1.0.0-windows-x64-portable.exe`, `...-arm64-portable.exe` | Windows programs that run without installing |
| `newsdesk-companion-1.0.0.zip` | The WordPress plugin, for Plugins > Add New > Upload |
| `SHA256SUMS.txt` | Checksums of the files above |

Needed on the Mac: Go, Node, Xcode command line tools, NSIS (`brew install nsis`). The Windows icon tool (go-winres) is pinned in go.mod and runs with `go tool`.

Release builds differ from `make build`: they read release notices from GitHub (`UPDATE_REPO`, default `mevijays/newsdesk`; set `UPDATE_REPO=` to build without the check), and they carry a release version. macOS and Windows show only the numbers of a version in their own version fields (1.0.0-beta appears there as 1.0.0); NewsDesk itself shows the full version.

## Publishing on GitHub

Releases are built and published by GitHub Actions (`.github/workflows/release.yml`) when a version tag is pushed:

1. Write the notes in `docs/releases/<version>.md` (for example `docs/releases/1.0.0.md`) for newsroom staff: what changed, in plain words, with the first-open steps while builds are unsigned. Without that file GitHub's generated notes are used.
2. Commit, then tag and push:
   ```sh
   git tag v1.0.0
   git push origin main v1.0.0
   ```
3. The workflow runs all checks (the CI workflow), builds on a macOS runner with `make release`, and creates the GitHub release with every file from `dist/<version>/`. Follow it with `gh run watch` or on the repository's Actions tab.

A tag with a suffix, such as `v1.0.0-beta`, becomes a **pre-release**. The update notice reads `https://api.github.com/repos/mevijays/newsdesk/releases/latest`, which skips pre-releases and drafts, so only stable releases are offered to users; beta users are told about the next stable release. The repository must stay **public** for the notice to work.

To build the same files on this Mac without publishing: `make release VERSION=1.0.0`.

Check before announcing: on a Mac, download the `.dmg` from the release page with a browser (so it is quarantined like a client's) and open it; on Windows, run the installer.

## Signing

Without the settings below the files are unsigned: the Mac app is ad-hoc signed (required on Apple silicon) and macOS asks users to approve it once; Windows SmartScreen warns about an unknown publisher. [INSTALL.md](INSTALL.md) explains both to users.

### Mac: Developer ID and notarisation

Needs an Apple Developer Program membership (paid, yearly).

1. In Xcode or on developer.apple.com, create a **Developer ID Application** certificate and install it in this Mac's login keychain. Check it with `security find-identity -v -p codesigning`.
2. Create an app-specific password for your Apple ID at account.apple.com, then save notarisation credentials once:
   ```sh
   xcrun notarytool store-credentials newsdesk-notary --apple-id YOU@EXAMPLE.COM --team-id TEAMID
   ```
3. Release with both set:
   ```sh
   APPLE_SIGN_IDENTITY="Developer ID Application: Your Name (TEAMID)" \
   APPLE_NOTARY_PROFILE=newsdesk-notary \
   make release VERSION=1.0.0
   ```

`scripts/package-mac.sh` then signs the app with the hardened runtime, notarises and staples it, builds the disk image, and signs, notarises and staples that too. Each notarisation usually takes a few minutes. Check the result with `spctl --assess --type open --context context:primary-signature -vv dist/1.0.0/NewsDesk-1.0.0-mac.dmg`.

In GitHub Actions, add these repository secrets instead (Settings > Secrets and variables > Actions); the release workflow then signs and notarises:

| Secret | Value |
|---|---|
| `APPLE_CERT_P12` | the Developer ID Application certificate and key exported as `.p12`, base64-encoded (`base64 -i cert.p12 | pbcopy`) |
| `APPLE_CERT_PASSWORD` | the password chosen when exporting the `.p12` |
| `APPLE_ID`, `APPLE_TEAM_ID`, `APPLE_APP_PASSWORD` | the Apple ID, team ID and app-specific password for notarisation |

### Windows: code signing

Code-signing keys now have to live on a hardware token or in a cloud service, so a plain `.pfx` file is no longer issued. Two common choices:

- **Azure Trusted Signing** (Microsoft's monthly service), used with [jsign](https://ebourg.github.io/jsign/) on the Mac.
- An OV or EV certificate from a certificate authority on a cloud HSM it supports, also with jsign or `osslsigncode`.

Whatever you choose, wrap it in one command that signs the file named as its last argument, and pass it in:

```sh
WINDOWS_SIGN_COMMAND="$PWD/scripts/sign-windows.sh" make release VERSION=1.0.0
```

For example, `scripts/sign-windows.sh` for Azure Trusted Signing (not in the repository; it holds your account details):

```sh
#!/bin/sh
exec jsign --storetype TRUSTEDSIGNING --keystore weu.codesigning.azure.net \
  --storepass "$(az account get-access-token --resource https://codesigning.azure.net --query accessToken -o tsv)" \
  --alias ACCOUNT/PROFILE --tsaurl http://timestamp.acs.microsoft.com/ --tsmode RFC3161 "$1"
```

The release then signs both Windows programs, the uninstaller inside the installer, and the installer itself. The release workflow does not sign Windows files yet; add a step that sets `WINDOWS_SIGN_COMMAND` once a signing service is chosen. Windows SmartScreen still warns for a while for a new certificate until enough people have installed it; EV certificates and Trusted Signing build that reputation faster.

## Before the first release

- Run the Windows checklist in [WINDOWS_TEST.md](WINDOWS_TEST.md) on a real PC. Nothing has run on Windows yet.
- Make the GitHub repository public, or the update notice never finds a release.
