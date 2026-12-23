# NewsDesk

NewsDesk is a desktop app for newsrooms that publish on WordPress. Reporters and editors write stories on their own computer, also without internet, and send them to the site when they choose.

Double-click it and it opens in your web browser. Everything is kept on your computer until you send it.

**Download:** [latest release](https://github.com/mevijays/newsdesk/releases) · **Help:** [Installing NewsDesk](docs/INSTALL.md) · [User guide](docs/USER_GUIDE.md)

## What it does

- **Several sites.** Connect one or more WordPress sites with a code from the NewsDesk plugin, or with an Application Password made for NewsDesk. Your normal WordPress password is never stored.
- **Writing.** An editor with headings, lists, quotes, tables, pictures with captions and alt text, links and embeds. It works in English, Hindi and Hinglish, and saves as you type.
- **Offline first.** Write, edit and queue stories without a connection; they are sent when the site can be reached again.
- **Publishing.** Preview a story, then save it as a draft, publish it now or schedule it.
- **Approval.** Writers who cannot publish send stories for review; anyone who can publish (admins, editors or a custom role with that right) approves them or sends them back with notes.
- **Checks before publishing.** Headline, featured picture, alt text, category, leftover template instructions and broken links. The checklist warns; it never blocks.
- **Templates** for breaking news, match reports, obituaries and interviews.
- **AI help (optional).** Spelling and grammar review and rewrites through any OpenAI-compatible service and key you configure yourself.
- **Site overview.** Stories by status, statistics, who is signed in, and WordPress core, theme and plugin versions and updates.
- **Update notice.** Tells you when a newer version is on GitHub. It never downloads or installs anything by itself, and it can be turned off in Settings.

## Install

| Computer | File on the release page |
|---|---|
| Mac, macOS 13 or later (Apple silicon or Intel) | `NewsDesk-<version>-mac.dmg` |
| Windows 10 or 11 | `NewsDesk-<version>-windows-setup.exe` |
| Windows, without installing | `NewsDesk-<version>-windows-x64-portable.exe` (`arm64` for ARM PCs) |
| WordPress plugin (recommended) | `newsdesk-companion-<version>.zip` |

Builds are not signed yet, so macOS and Windows ask once before the first start. [docs/INSTALL.md](docs/INSTALL.md) explains what to click.

### The WordPress side

NewsDesk needs WordPress 6.0 or later, served over HTTPS. The recommended way to connect is the NewsDesk Companion plugin: it has one address of its own, so it also works on sites that block the REST API or Application Passwords ([how it works](docs/PLUGIN_CONNECTION.md)). Without the plugin, NewsDesk connects through the REST API with an Application Password, if the site allows both.

The **NewsDesk Companion** plugin (in [companion/](companion/)) also adds what WordPress does not offer on its own: a News Writer role (like Contributor, but may upload pictures), signed-in users, version and update information, editing locks, review notes and SEO fields. Install it from **Plugins > Add New > Upload Plugin**.

## Where data is kept

- Stories, profiles and settings are in a SQLite database in a hidden `.newsdesk` folder in your home folder, created on first start.
- Connection keys, Application Passwords and AI keys are encrypted. The key for that is kept in the macOS Keychain or the Windows Credential Manager.
- The app listens only on `127.0.0.1` and needs a one-time sign-in token from the launcher, so other programs and other computers cannot use it.

More detail: [docs/SECURITY.md](docs/SECURITY.md).

## For developers

NewsDesk is a single Go program with the web UI embedded in it. It needs no CGO.

| Part | Folder | Built with |
|---|---|---|
| Launcher and local service | [cmd/newsdesk](cmd/newsdesk), [internal/](internal) | Go, SQLite (modernc), go-keyring |
| Web UI | [web/](web) | React, TypeScript, Vite, Tailwind CSS 4, Tiptap, Chart.js |
| API contract | [contracts/openapi.yaml](contracts/openapi.yaml) | OpenAPI |
| WordPress plugin | [companion/](companion) | PHP |
| Packaging | [packaging/](packaging), [scripts/](scripts) | lipo, hdiutil, NSIS, go-winres |

You need Go (version in [go.mod](go.mod)) and Node.js 26.

```sh
make build          # web UI, then bin/newsdesk
make test           # Go tests
./scripts/check.sh  # everything CI checks: gofmt, vet, race tests, web tests, all four builds
```

Work on the UI without Go, against a pretend service:

```sh
cd web && npm ci && npm run dev:mock
```

The mock's starting states are listed in [web/README.md](web/README.md).

### Browser tests

The end-to-end suite drives the real app in Microsoft Edge against two WordPress sites in Docker (6.8 and 7.2):

```sh
make wp-up wp-seed  # start and fill the test sites
make e2e            # build the test binary and run the suite
```

The tests never touch your own `~/.newsdesk` or Keychain. Details: [docs/E2E.md](docs/E2E.md).

### Releases

Pushing a tag such as `v1.0.0` runs the checks on GitHub, builds the Mac disk image, the Windows installer and portable programs and the plugin zip, and publishes them as a GitHub release. A tag with a suffix, such as `v1.1.0-beta`, becomes a pre-release. To build the same files locally:

```sh
make release VERSION=1.0.0
```

Signing and the full steps: [docs/RELEASING.md](docs/RELEASING.md).

## Documents

| Document | For |
|---|---|
| [INSTALL.md](docs/INSTALL.md) | Installing and first start |
| [USER_GUIDE.md](docs/USER_GUIDE.md) | Using NewsDesk |
| [SECURITY.md](docs/SECURITY.md) | How passwords and data are protected |
| [RELEASING.md](docs/RELEASING.md) | Building, signing and publishing a release |
| [WINDOWS_TEST.md](docs/WINDOWS_TEST.md) | Checklist for testing on a Windows PC |
| [E2E.md](docs/E2E.md) | The browser test suite |
| [IMPLEMENTATION_PLAN.md](docs/IMPLEMENTATION_PLAN.md), [PROGRESS.md](docs/PROGRESS.md) | Design decisions and progress |

## Status

1.0.0-beta.3 is the current test version. Windows builds have not yet been tried on a real PC, and the builds are not yet signed.
