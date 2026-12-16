# NewsDesk: implementation plan

Working name: **NewsDesk** (rename any time before milestone 5). Written 2026-12-10. Status: **approved, milestones 1 to 4 done on macOS**.

A single Go program for Windows and macOS. The user double-clicks it, their default browser opens, and they write, edit and review news stories offline. The app talks to WordPress only to sync, publish or schedule.

## 1. Decisions

| Area | Choice | Why |
|---|---|---|
| WordPress connection | Core REST API (`/wp-json/wp/v2`) | Built into every modern WordPress. WordPress has no SOAP API. XML-RPC is widely blocked by hosts and security plugins. |
| Sign-in | WordPress **Application Password**, created through a guided "Connect" button | Core REST does not accept the normal account password. See 2.1. |
| Extra site data | Our own small optional **companion plugin** (PHP), written in this repository | Core REST does not expose logged-in users or available updates. No third-party plugin is required for any feature. See 2.2. |
| Local storage | SQLite through `modernc.org/sqlite`, in `~/.newsdesk/` | No C compiler needed. Test build worked for macOS and Windows, Intel and ARM, from this Mac. Full-text search (FTS5) works. |
| Secrets | Encrypted in SQLite (AES-256-GCM), key held in macOS Keychain or Windows Credential Manager | Keeps everything in SQLite as requested, but a copied database file does not leak passwords. |
| Frontend | React, TypeScript, Tailwind CSS 4, Font Awesome 4.7, Chart.js 4, built by Vite and embedded in the binary | Works fully offline, no CDN. |
| Editor | Tiptap 3 (MIT core and extensions) with our own WordPress block converter | Mature and free. The converter is the hard part, see 2.4. |
| AI | Any **OpenAI-compatible** endpoint. The user enters base URL, key and model in Settings | Publishers choose and pay for their own provider, including a local model. AI stays off and hidden until configured. |
| Languages | English, Hindi (Devanagari) and Hinglish (Hindi in Latin letters, or mixed) | See 2.7. |

## 2. Findings that shape the design

### 2.1 Sign-in: user ID and password needs one change
WordPress REST accepts an *Application Password*: a separate, revocable password for one app. The profile form still asks for site URL and username, then:

1. The app checks the site and confirms Application Passwords are available.
2. **Connect** opens the site's own approval page. The user logs in there as usual, so two-factor login and captchas keep working.
3. On WordPress 7.0 and later, the password returns to the app automatically. Releases up to 6.9 refuse to redirect to a local `http://` address, so there the user copies the password and pastes it once.

The real account password is never stored. Requirements: WordPress 5.6+, HTTPS. The connection checker must explain the common failures in plain words: no HTTPS, feature disabled by a security plugin such as Wordfence, `Authorization` header removed by the host, REST API blocked.

### 2.2 What core REST gives, and what needs the companion plugin

| Feature | Core REST only | With companion plugin |
|---|---|---|
| Write, edit, schedule, publish, media, categories, tags | Yes | Yes |
| Post totals, drafts, pending, scheduled | Yes | Yes |
| Plugin and theme list with versions | Yes, admin accounts | Yes |
| WordPress core version | Admin accounts, WordPress 6.9+ | All supported versions |
| Update available | Partly: compare with wordpress.org; premium plugins are missed | Yes, the site's own update data |
| **Users logged in now** | **No** | Yes, from WordPress sessions |
| SEO fields (Yoast, Rank Math) | Not reliably | Yes |
| "Someone else is editing" warning | No | Yes |
| Writer role that can upload images but not publish | No | Yes |

Comparing with wordpress.org from the app sends plugin names from the user's computer to wordpress.org, so that fallback is off until the user enables it. The app works without the companion plugin and hides what it cannot show.

### 2.3 "Publish later" when the laptop is closed
If only the desktop app did the publishing, a closed laptop would mean a missed story. So:

- **Online when scheduled:** the app sends the post to WordPress at once with status `future`. WordPress publishes it at the set time, with the laptop on or off.
- **Offline when scheduled:** the post waits in the outbox and goes out on reconnect. If the time has already passed, the user's setting decides: publish immediately, or ask (default: ask).
- **After the due time:** the app checks the post went live and warns on a missed schedule. WordPress's scheduler depends on site visits, so low-traffic sites should use a real server cron.

Times are stored in UTC and shown in the **site's** timezone, with the user's local time beside it when different.

### 2.4 Editing existing posts must not damage them
WordPress stores posts as HTML with block markers. Any block the editor does not understand (page builders, plugin blocks) is kept byte for byte as a locked card. Opening and saving a post without changes must produce identical content. This is a release-blocking test.

### 2.5 Approval and roles
- The app reads the user's **capabilities**, not role names, so custom roles work. `publish_posts` shows Publish, Schedule and Approve. Without it the button is **Submit for review** (status `pending`).
- WordPress enforces this too, so the app cannot be used to bypass it.
- The default **Contributor** role cannot upload images. The companion plugin therefore adds a "News Writer" role: upload yes, publish no.

### 2.6 Desktop behaviour
- On macOS, double-clicking an app that is already running does not start it again, so the browser would not reopen. The program you click is therefore a short launcher: it starts the background service if needed, opens the browser and exits.
- One instance at a time. Quit is in the UI. Optional start at login.
- Windows does not hide dot folders, so the app also sets the hidden attribute.
- Unsigned downloads trigger macOS Gatekeeper and Windows SmartScreen warnings. Client distribution needs an Apple Developer ID and a Windows signing certificate. Development does not.

### 2.7 English, Hindi and Hinglish
- **Search:** SQLite's default word splitter breaks Hindi words at every vowel sign. The index is configured to keep them whole (tested).
- **Web addresses:** WordPress stores Hindi slugs percent-encoded, about nine characters per letter, with a 200-character limit, so long Hindi headlines get cut. The editor offers a Latin-letter slug suggestion that the writer can change.
- **Spelling and AI:** Hinglish has no standard spelling. AI review must keep the writer's language and script, must not translate or convert between Devanagari and Latin, and must not mark Hinglish words as English mistakes. The story language can be set to Auto, English, Hindi or Hinglish.
- **Typing and display:** composition from Hindi keyboards must not be interrupted by autosave or shortcuts. Fonts fall back to Devanagari fonts on both systems. Word counts and reading time are checked on Hindi text.
- No right-to-left support is needed.

### 2.8 AI endpoint differences
"OpenAI-compatible" services differ. The app uses only the chat completions call, does not depend on optional features such as strict JSON output, checks every answer, and has a **Test connection** button. Quality in Hindi depends on the model the publisher picks. Story text is sent to that endpoint only when the user presses an AI button.

## 3. Architecture

```
 double-click -> launcher -> background service (127.0.0.1 only) -> default browser
                                   |
      +-------------+--------------+-------------+--------------+
   Local API     SQLite store   Sync engine   Scheduler      AI service
   + embedded    + media files  (outbox,      (due posts,    (review,
     web UI                      pull, merge)  verification)  rewrite)
                                   |
                        WordPress REST API + optional companion plugin
```

### Repository layout (each folder has one owner during parallel work)
```
cmd/newsdesk/          launcher and service entry point
internal/api/          local HTTP API, sessions, security middleware
internal/store/        SQLite, migrations, queries
internal/secrets/      encryption and OS keychain
internal/wp/           WordPress client, discovery, connection checker
internal/sync/         outbox, pull, conflicts, scheduler
internal/ai/           OpenAI-compatible client, review and rewrite logic
internal/desktop/      single instance, open browser, hidden folder, autostart
web/src/editor/        Tiptap editor and WordPress block converter
web/src/pages/         dashboard, posts, review, media, site health, settings
companion/             WordPress plugin (PHP)
contracts/             OpenAPI file, shared types and fixtures
test/e2e/              Docker WordPress and browser tests
```

### Local data
`~/.newsdesk/newsdesk.db`, plus `~/.newsdesk/media/` for image files. Metadata is in SQLite; large images are kept as files so the database stays fast. Created on first launch by versioned migrations, with an automatic backup before each upgrade.

| Table | Holds |
|---|---|
| `profiles` | site URL, username, encrypted password, capabilities, timezone, last sync |
| `posts` | local ID, WordPress ID, title, editor JSON, block HTML, excerpt, slug, status, schedule, SEO, last synced copy, sync state |
| `post_versions` | local history for undo and comparison |
| `media` | file hash, path, alt text, caption, credit, WordPress ID, upload state |
| `terms`, `post_terms` | categories and tags |
| `outbox` | queued actions, order, attempts, next retry, last error |
| `review_notes` | approval feedback |
| `site_snapshots` | versions, updates, users, counts, for offline viewing and charts |
| `ai_runs` | action, model, tokens when the endpoint reports them |
| `settings`, `activity_log`, `posts_fts` | preferences, audit trail, offline search |

### Sync rules
1. Autosave goes to SQLite within about a second. The network is never involved in typing.
2. Publishing queues ordered steps: upload images, create or find the post, set final content and status, verify.
3. **No duplicates:** if the connection drops after WordPress created a post, a retry must find it rather than create a second. The app first creates a draft under a unique temporary slug and looks for that slug before retrying.
4. **Conflicts:** before updating, the app compares the server's modified time with the last synced copy. If someone changed the post in WordPress, the user sees both versions side by side. Nothing is overwritten silently.
5. **What you approve is what goes out:** a submit stores a copy of the story in the outbox. Later typing is not included until the next submit.
6. The block markup is the only stored form of the story text. There is no second editor format that could differ from it.
7. Network failures retry with increasing delay. Permission and validation errors stop and tell the user what to fix.

### Security
- Listens on `127.0.0.1` only, rejects unexpected `Host` and `Origin` headers, and requires a one-time launch token exchanged for a strict session cookie. This stops other websites from controlling the app through the browser.
- Content from WordPress is untrusted: sanitised on import, previews run in a sandboxed frame, strict Content Security Policy.
- Credentials never reach the browser or the logs. HTTPS is required except for local test sites.

## 4. Feature scope

### Version 1 (everything you listed)
- **Profiles:** create, test, select, edit, delete; several sites per user.
- **Editor:** headings, lists, quotes, tables, links, embeds, galleries, image captions, alt text and credit, drag-drop and paste, clean paste from Word and Google Docs, slash menu, find and replace, focus mode, word count and reading time, version history, categories, tags, featured image, excerpt, slug.
- **Images:** offline library, crop and resize, compression before upload.
- **Preview:** instant offline preview at desktop, tablet and phone widths; true theme preview on the site when online.
- **AI review:** spelling, grammar and clarity shown as individual accept or reject suggestions.
- **AI rewrite:** selection or whole story; shorter, longer, simpler, formal, headline options, summary. Always shown as a comparison, never applied automatically.
- **Publishing:** draft, submit for review, publish now, publish later, outbox view.
- **Approval:** pending queue, compare changes, approve, schedule, or return with a note.
- **Dashboard:** total, draft, pending, scheduled and published counts; posts per day, per author and per category (Chart.js).
- **Site health:** core, theme and plugin counts, versions and available updates; logged-in users.

AI needs an endpoint the computer can reach; a local model also works offline. Otherwise the browser's own spellcheck still works.

### Suggested additions, in priority order
1. **Pre-publish checklist:** featured image, alt text, category, headline length, broken links. Cheap, and prevents the most common newsroom mistakes.
2. **Story templates:** breaking news, match report, obituary, interview.
3. **Editorial calendar:** drag scheduled stories between days.
4. **Breaking news mode:** headline and two lines, published in seconds, expanded later.
5. **House style rules:** preferred spellings and banned words, used by AI review and the checklist.
6. **Corrections log:** dated correction notes on published stories.
7. **AI helpers:** SEO title and description, tags, alt text, social captions, translation between English and Hindi.
8. **Publish to several sites** from one story.
9. **Page-view statistics** from Jetpack or Google Analytics. WordPress core does not count views.

Items 1 and 2 are included in milestone 4. The rest are for version 2.

## 5. Build plan with sub-agents

I act as lead: I write the contracts first, give each agent one package and its own folders, review every result, run the tests myself, and only then merge. At most four agents run at once, and no two touch the same files.

### Milestone 0: foundation (lead, no sub-agents)
Git repository, project skeleton, OpenAPI contract, database schema, fixtures, Docker WordPress test sites (one 6.x, one 7.2), CI script.
**Done when:** an empty app builds for all four targets and opens a page in the browser.

### Milestone 1: core engine (4 agents in parallel)
| Package | Agent builds | Done when |
|---|---|---|
| A. Store and secrets | migrations, queries, encryption, keychain, search | first launch creates everything; no plain-text secret in the database file |
| B. WordPress client | discovery, connect flow, posts, media, terms, users, checker | passes against both Docker sites, with clear messages for each failure in 2.1 |
| C. Desktop shell and local API | launcher, single instance, sessions, middleware, endpoints | second double-click reopens the browser; forged Host and Origin requests rejected |
| D. UI shell | layout, design system, profile screens, light and dark mode | runs against mock data from the contract |

**Checkpoint for you:** create a profile and connect to a real site.

### Milestone 2: writing and publishing (4 agents)
| Package | Agent builds | Done when |
|---|---|---|
| E. Editor and block converter | Tiptap editor, converter, locked unknown blocks, paste cleanup | fixture posts round-trip byte for byte |
| F. Sync and scheduler | pull, outbox, retries, conflicts, scheduling, verification | survives network loss and a forced kill at every step with no duplicate or lost post |
| G. Post screens and media | lists, filters, search, media library, image tools, preview | full offline session works with the network disabled |
| N. Local API and image files | story, sync and media routes; image storage, resizing, cropping | every route in the contract tested against the real store |

**Checkpoint for you:** write offline, reconnect, publish and schedule. This is the first version worth showing a client.

### Milestone 3: AI, approval, site data (4 agents)
| Package | Agent builds | Done when |
|---|---|---|
| H. AI | endpoint settings and test button, review, rewrite, streaming, usage tracking | suggestions apply at the right place in English, Hindi and Hinglish samples; malformed answers, timeouts and not-configured state handled; tested against at least two different endpoints |
| I. Companion plugin | status, updates, sessions, SEO, edit lock, writer role | permission checks tested per role; passes WordPress Plugin Check |
| J. Approval | capability logic, review queue, comparison, notes | tested as writer, editor, admin and a custom role |
| K. Dashboard and site health | charts, versions, updates, logged-in users | correct with and without the plugin, and offline |

### Milestone 4: hardening (2 agents, then lead)
- L. End-to-end browser tests of every version 1 feature on both WordPress versions.
- M. Pre-publish checklist, story templates, keyboard and accessibility pass, user guide.
- Lead: security review, performance with 10,000 posts, database upgrade and restore test.

### Milestone 5: release
macOS app in a DMG, Windows installer and portable EXE, signing and notarisation, update notice, install test on a clean Windows PC and Mac.

### Tracking
`docs/PROGRESS.md` is created in milestone 0: one row per package with owner, state, test evidence and open issues. A package is marked done only after I have run its checks myself.

## 6. Main risks

| Risk | Response |
|---|---|
| Block converter damages existing posts | Locked unknown blocks, byte-for-byte tests, local history, real client posts as fixtures |
| Client host or security plugin blocks REST | Connection checker in milestone 1; test client sites early |
| Duplicate or missed publishing | Temporary slug lookup, kill tests, post-publish verification |
| Contributor accounts cannot upload images | Detect at connect; offer the News Writer role |
| AI changes facts or quotes | Comparison view, explicit accept, prompts that protect names, numbers and quotes |
| Windows behaviour differs | Needs a real Windows machine or VM by milestone 1; this Mac can build for Windows but not test it |

## 7. Decisions from the client side

| # | Question | Answer (2026-12-10) |
|---|---|---|
| 1 | Application Password sign-in | Accepted |
| 2 | Companion plugin | Accepted; we write any required plugin ourselves |
| 3 | Languages | English, Hindi in Unicode, and Hinglish |
| 4 | AI | Optional. Each publisher enters their own OpenAI-compatible endpoint and key |
| 5 | Apple Developer account and Windows signing certificate | 2026-12-16: release unsigned for now; signing and notarisation switch on once they exist (docs/RELEASING.md) |
| 6 | Release name, update source, Windows testing | 2026-12-16: keep the name NewsDesk; update notice reads GitHub releases of mevijays/newsdesk, to be made public; no Windows PC yet, so docs/WINDOWS_TEST.md is run later |

## 8. Evidence

Checked directly for this plan:
- WordPress source, 6.8 to 7.2: local redirect allowed from 7.0; status and plugin-list permission checks; no update field in the plugin or theme endpoints; version data for admins from 6.9; Contributor lacks `upload_files`.
- Test build: SQLite and keychain libraries compiled without a C compiler for macOS and Windows, Intel and ARM, about 6 MB each. The macOS ARM build was run; the Windows builds were not.

Not yet proven: the connect flow on a live site, the converter on real client posts, and anything running on Windows.

References:
- [Application Passwords integration guide](https://make.wordpress.org/core/2020/11/05/application-passwords-integration-guide/)
- [REST posts](https://developer.wordpress.org/rest-api/reference/posts/), [plugins](https://developer.wordpress.org/rest-api/reference/plugins/), [themes](https://developer.wordpress.org/rest-api/reference/themes/)
- [WordPress 7.2 field guide](https://make.wordpress.org/core/2026/11/20/wordpress-7-2-field-guide/)
- [XML-RPC risks (Kinsta)](https://kinsta.com/blog/xmlrpc-php/)
- [Missed schedules (Hostinger)](https://www.hostinger.com/tutorials/how-to-fix-wordpress-missed-schedule/)
- [DNS rebinding and local servers (GitHub)](https://github.blog/security/application-security/dns-rebinding-attacks-explained-the-lookup-is-coming-from-inside-the-house/)
- [Opening apps safely on Mac (Apple)](https://support.apple.com/en-au/102445)
