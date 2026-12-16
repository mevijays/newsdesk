# Security review

Lead review for milestone 4, 2026-12-12. It covers what NewsDesk protects, how, and what is left.

## What needs protecting
- **Site credentials:** application passwords for each profile, and the AI key.
- **Unpublished stories:** drafts, embargoed and scheduled stories, and review notes.
- **The sites themselves:** NewsDesk can publish, so anyone who can drive it can publish.

## Who could attack, and how
- **A web page open in the same browser.** It could try to call the local service: cross-site requests, DNS rebinding, or framing.
- **Hostile content in a story.** Stories come from the site, from pasted text, and from AI answers. Script in them could run in the app's page.
- **A site, AI endpoint or link target that answers in a hostile way.** It could redirect requests, send huge answers, or try to collect credentials.
- **Another program or account on the same computer.**

## Defences checked
| Area | How it is protected | Evidence |
|---|---|---|
| Local service | Listens on 127.0.0.1 only. The Host header must be `127.0.0.1:<port>`, which defeats DNS rebinding; `localhost` is redirected for page loads only. | internal/api/api.go; route and guard tests |
| Requests from other pages | Every API call needs three things: the session cookie (HttpOnly, SameSite=Strict), our own Origin, and `X-NewsDesk: 1` on writes, which no cross-origin page can send without a preflight we never grant. `Sec-Fetch-Site` must be same-origin or absent. A test fails if any route lacks the guard. | internal/api/stories_test.go route contract tests |
| Starting a session | Only the launcher can ask for a launch token. It needs the secret in `run.json` (mode 0600). Tokens are used once, expire in a minute, and are compared in constant time. Prefetch and HEAD requests cannot use one up. | internal/api/launch.go |
| Page hardening | The CSP allows scripts from the app only, with no inline script. Framing is denied, `nosniff` is set, nothing is cached, and the referrer stays same-origin. | internal/api/ui.go |
| Story HTML | Every preview, comparison and rendering goes through DOMPurify with forms, frames, styles, event handlers and data attributes removed. Embeds become plain links. Parsing happens in a `<template>`, where nothing runs. | web/src/editor/render.ts |
| Credentials at rest | Application passwords and the AI key are encrypted with AES-GCM. The master key is in macOS Keychain or Windows Credential Manager. The database file is 0600 and the data folder 0700. | internal/secrets; internal/store |
| Credentials in transit | Application passwords are sent only in the Authorization header, only to the profile's own origin. Signed requests never follow redirects to another origin, and HTTPS is never downgraded to HTTP. The AI key is sealed with its endpoint's origin, so changing the AI address cannot send the old key to a new host. Cross-host redirects are refused. | internal/wp/client.go; internal/ai/key.go |
| Logs | Logs record the route pattern, never the URL, so no tokens or queries. No password, key or story text is logged. | internal/api/api.go. Checked on 2026-12-15: a test copy took a wrong and a right password, saved a Hindi story and went offline. Its logs held neither the password nor any story text, and the database had no plain password. Browser test reports are scanned for test passwords on every run. |
| Pictures | A pixel limit is checked before decoding. Uploads have a size cap. Files are stored under the profile's folder with names the app makes, never names from the user. | internal/media |
| Companion plugin | Every route has a capability check: `edit_posts`, `edit_post` for that post, `list_users`, or `activate_plugins` for software versions. No raw SQL. Output is plain data. Nothing about the site's visitors leaves the site. WordPress Plugin Check reports no errors. | companion/newsdesk-companion |
| Test builds | The browser-test binary (`-tags e2etest`) keeps its key in a file and has an offline switch. Release builds contain neither; checked by searching the release binary. | cmd/newsdesk/testseams*.go |

## Remaining risks
- **Cookies are shared between ports on 127.0.0.1.** Another program that the user visits on 127.0.0.1 could receive the session cookie. A program that can already run as the same user has full access anyway, so this matters only for software run by another account on the same computer. Accepted.
- **Remote images in previews.** Story previews load images from the sites' own addresses, so the site sees the request. Accepted: the site is the user's own.
- **Anyone at the unlocked computer can use NewsDesk.** It does not ask for a password once open. That is the same as a browser signed in to WordPress. Accepted for version 1; an app lock could come later.
- **Windows has not been tested.** File modes do not apply there, so the data folder relies on the user profile's own permissions. To be checked on a real Windows machine in milestone 5.
- **The update check asks GitHub once a day** (milestone 5, internal/updates). It is one unauthenticated `GET https://api.github.com/repos/<UpdateRepo>/releases/latest`, at most once every 24 hours plus up to 3 hours of random delay, and on **Check now** (at most once a minute). GitHub receives the computer's IP address and the `User-Agent: NewsDesk/<version>` header, plus the ETag of its previous answer. Nothing about the user, their sites or stories is sent; no cookie, no sign-in, no ID. Answers are capped at 1 MB with a 15 s timeout, redirects are followed only within the API host, drafts and pre-releases are ignored, and release notes are never read. The download link is accepted only as `https://github.com/<UpdateRepo>/releases/...`, else the page falls back to `.../releases/latest`; the page opens it in a new tab with `rel="noopener noreferrer"`. NewsDesk never downloads or installs anything. Failures are logged once at info level and retried the next day; a GitHub rate-limit reset later than that is respected. It is on by default and off in Settings; off means no request at all. Builds without `UpdateRepo` and `dev` / `-dev` builds contain no check. The browser-test build reads its API address from `TEST-ONLY-update-api` in the data folder and never reaches GitHub; release builds do not contain this. Accepted: an IP address and version are what any download from GitHub reveals too.
- **Link checker requests come from the user's computer.** It checks only absolute http(s) links, at most 50 at a time, with no cookies or credentials. Bodies are read only up to 64 kB, and the whole check ends after 30 s. It never connects to NewsDesk's own port; this is checked when each connection is made, so a hostile domain that resolves to 127.0.0.1 is caught too. Other local and private addresses are checked, as a reader's browser on the same network would reach them. Accepted: a story linking to a router page makes one GET to it, which is what a reader opening the story would do.
