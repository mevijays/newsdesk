# Progress

A package is **done** only after the lead has run its checks. Plan: [IMPLEMENTATION_PLAN.md](IMPLEMENTATION_PLAN.md).

| Package | Owner | State | Evidence | Open issues |
|---|---|---|---|---|
| M0 Foundation | lead | done | Builds for macOS and Windows, Intel and ARM. WordPress 6.8 and 7.2 test sites accept application passwords over HTTP and HTTPS. | Windows builds not run on Windows |
| Test data | lead | done | Local Docker WordPress is used for all tests (user decision, 2026-12-10); the copy of vishwakarmakiran.com on devk8s was dropped. Each site has 169 posts and 10 images in English, Hindi and Hinglish, with classic, plugin-block, table, embed and column posts for round-trip tests. | |
| A. Store and secrets | agent A | done | Lead reran tests with the race detector: pass, coverage 90% and 88%. Lead read the migration, locking, outbox and encryption code. | Windows not exercised yet |
| B. WordPress client | agent B | done | Lead reran all tests, including live ones on WordPress 6.8 and 7.2: pass. Lead read the transport, error, sign-in, post and media code. | Real Wordfence, Cloudflare and header-stripping hosts only simulated; Wordfence menu paths in messages not checked |
| C. Desktop shell and local API | agent C | done | Lead reran tests with the race detector, including real two-launcher and crash tests: pass. Lead read the security, connect and launcher code. | Windows not run; macOS app bundle, login item and opening of the default browser not exercised |
| D. UI shell | agent D | done | Lead reran type check, 113 tests and build: pass. Lead viewed first launch, profiles, dashboard, settings and the connect flow with mock data, in light and dark. | Approval tab not yet opened in a real Chrome, Safari or Edge; not viewed on Windows |
| Milestone 1 end to end | lead | done on macOS | 2026-12-10, real build with a temporary data folder: approval with automatic return on 7.2 as editor; pasted password on 6.8 as contributor; wrong password; site down; second launch; forced kill and restart with the key read from the real Keychain; password revoked on the site; profile deleted and its password revoked; quit. No password in the log, address bar or referrer. | Run in the app's built-in browser, which blocks pop-ups, so the approval page was opened by its address. Not run on Windows. Reconnect was offered but not completed |
| Milestone 2 end to end | lead | done on macOS, 7.2 | 2026-12-11, real build, temporary data folder, editor account. First sync brought all 169 stories (after fixing paging over equal modified times). With the site stopped: wrote a Hindi story, added a photo with alt text, a category and a new Hindi tag, pressed Publish ("waiting to be sent"), typed more afterwards ("changes since you pressed Publish are not included"), scheduled a Hinglish story. Site started: both sent within about 2 minutes; the site got exactly the approved text, one copy of the photo with its real address, the tags and categories, no temporary slug or old slug. Update sent the later edit without uploading the photo again. A desk edit on the site plus a local edit gave a conflict; "take the site's version" kept mine in the history. The scheduled story got the not-published warning when WordPress did not run its timer, and followed to published once it did. | Not run in the app: 6.8, contributor, forced kill while sending (covered by the engine's tests, live on both sites). The Docker sites cannot run WordPress's timer by themselves; a reconnect after an outage takes up to 2 minutes |
| M2 contracts and store | lead | done | `core`, `openapi.yaml`, `types.ts`, `editor/contract.ts`, migration 2. Store tests with the race detector pass, including upgrade from version 1 and user and engine writing at once. | |
| E. Editor and block converter | agent E | done | Type check and 128 tests pass (lead rerun). Every fixture from the test sites and 400 random stories come back byte for byte; editing one block leaves the others identical. Block scanning matches `parse_blocks` of 7.2; classic text matches `wpautop`; word counts match Go. 35 created blocks valid in WordPress 6.8 and 7.2. Tried in a real browser. Lead read the sanitiser. | Not tested: real Hindi input method, real clipboard, Safari, Firefox, Windows, screen readers |
| F. Sync and scheduler | agent F | done | Race tests pass (lead rerun, live tests on 7.2 and 6.8 included). Crash matrix of 217 cut points (kill or lost connection before and after each site call, with and without user edits): one post, one copy per image, no temporary slug, no lost edit. Randomised two-sided editing; real SIGKILL test. Lead read the send, compare and trash code and added a warning when a status changed on the site is kept. Wired in cmd/newsdesk/syncer.go. | Not tested: multisite, slug-rewriting plugins, first pull of a very large site, Windows at run time |
| G. Story screens and media | agent G | done (mock only) | Type check, 368 web tests and the production build pass (lead rerun; no mock code in the build, editor in its own chunk). Autosave keeps every edit until the service confirms it, one request at a time, emergency copy in the browser when the service stops. Lists, story screen, publishing, conflicts, history, preview, images, outbox, dashboard seen in Chrome in mock mode, light, dark and phone width. Lead read the save logic. | Not yet run against the real service; contract gaps: no route to create a category, no submitted revision on a post |
| N. Local API and image files | agent N | done | Every contract route against the real store; a test compares registered routes with openapi.yaml and another fails on any unguarded route. Race tests pass (lead rerun). PATCH of a 50 kB story p95 3.9 ms; 24 MP JPEG upload 0.45 s, about 100 MB peak. Pictures: EXIF orientation, location data removed, P3 kept, bombs refused before decoding. Site pictures only from public addresses or the site's own host. Lead read remote fetching, guards, saving and history. | Sync engine still a stand-in in cmd/newsdesk/syncer_standin.go |
| M3 contracts | lead | done | internal/core/site.go and services.go; Store and WordPress methods; migration 0003 with store tests; routes registered with placeholders in internal/api/{ai,review,health,companion}.go and cmd/newsdesk/*wire.go; openapi.yaml and web/src/api/types.ts. Ollama with qwen2.5:1.5b and llama3.2:1b on http://localhost:11435 (compose profile "ai", user decision 2026-12-11). | |
| H. AI | agent H | done | Race tests pass (lead rerun); live tests behind `NEWSDESK_LIVE_AI=1`. In the real build against Ollama qwen2.5:1.5b on 2026-12-11: connection test 1.1 s; review in English, Hindi and Hinglish 11 to 22 s; streamed rewrites (shorter, headlines, simpler) 7 to 10 s; usage counted. Live tests on an idle machine: both models answered every language; qwen2.5 fixed "घोशणा" to "घोषणा" and "Goverment" to "Government"; one llama3.2 Hinglish review hit the 3-minute limit while other tests loaded the machine. The key is sealed with its origin and redirects to other hosts are refused. The app's own checks flagged a Hindi rewrite that came back in English with an invented fact (`ai_script`, `ai_names`). | Suggestion quality only seen with 1–1.5B models, which are weak in Hindi; not tried with a strong hosted model. On a busy machine CPU-only Ollama hit the 3-minute limit |
| I. Companion plugin | agent I | done | Plugin Check: no errors (lead rerun after the update-check change). Active on 7.2, not installed on 6.8; live tests on both pass. Every route checks a capability; nothing about the site's visitors leaves it. SEO sent as `newsdesk_seo` for Yoast and Rank Math (both installed briefly on the test site only, then removed). The app offers the plugin as a zip. | Notes since a cursor are capped at 500 posts in default order: on a large site the first fetch can miss notes (milestone 4: start the cursor at 30 days back, order by latest note) |
| J. Approval | agent J | done | Race tests pass, live included (lead rerun). In the real build on 7.2: a contributor sent a Hindi/Hinglish story for review, the desk chief returned it with a note, the writer saw the note, changed the story and sent it again, the chief approved and published. Review queue viewed as the chief (42 stories). | Queue reads at most 1,000 stories, 200 a page; notes are fetched once per story |
| K. Dashboard and site health | agent K | done | Race tests pass, live included (lead rerun). Counts match WP-CLI on both sites (7.2: 97 published, 16 drafts, 45 pending, 12 scheduled; 6.8: 96 published). As admin with the plugin: WordPress, PHP, 3 plugins, 4 themes, 3 signed-in accounts. As editor: what WordPress allows, with the reason. Without the plugin (6.8): REST data and what the plugin would add. Statistics stay fresh 15 minutes; offline shows the stored copy. Dashboard and health pages viewed. | Per-plugin "update known" is all or nothing; a theme with the same name as a wordpress.org theme can show a false update when comparing with wordpress.org |
| Milestone 3 end to end | lead | done on macOS | 2026-12-11, real build, temporary data folder, profiles for a 7.2 contributor, a 7.2 desk chief, a 7.2 admin and a 6.8 admin. Review round trip with notes in both directions; health, statistics and signed-in users per account; AI through the app with Ollama. Found and fixed: the writer never learned the desk published their story (WordPress leaves posts the account cannot edit out of `context=edit` lists and refuses them singly), now read in `context=view` with a warning; the review queue asked the service for 500 stories when it allows 200 (the mock cut it down silently, so tests passed); health said "up to date" when WordPress had never checked for updates. | Not run on Windows |
| L, M (milestone 4) | | not started | | |
| Release (milestone 5) | | not started | | |

## Wiring agreed between packages

```go
store.Open(ctx, path string) (*store.DB, error)      // implements core.Store; runs migrations; (*DB).SQL() *sql.DB
secrets.New(db *sql.DB, keys secrets.KeyStore) *secrets.Vault   // implements core.Secrets
secrets.OSKeyStore() secrets.KeyStore                // macOS Keychain or Windows Credential Manager
wp.New(wp.Options{HTTPClient, UserAgent}) *wp.Client // implements core.WordPress
api.New(api.Deps{Store, Secrets, WordPress, Sync core.Syncer, Media *media.Library, UI fs.FS, ...}) // http.Handler plus lifecycle hooks
media.Open(dir string, client *http.Client) (*media.Library, error) // implements core.MediaFiles; files under dir/<profile>/
syncer.New(syncer.Deps{Store, Secrets, WordPress, Files core.MediaFiles, Log, Now}) *syncer.Engine // implements core.Syncer
(*syncer.Engine).Run(ctx)                            // blocks until ctx ends and running work has stopped
// Milestone 3: each returns the core interface, built in cmd/newsdesk/<name>wire.go
ai.New(...) core.AI; review.New(...) core.Reviews (+ Run); health.New(...) core.Health; companion.New(...) core.Companion
```

`NEWSDESK_HOME` overrides the data folder (default `~/.newsdesk`). Tests must always set it to a temporary folder.

## Carried forward

For milestone 2 (package F unless noted):
- `Store.PatchProfile` now exists; the API must use it for every change to an existing profile (package N).
- The sync engine must call `PruneOutbox` and `PruneAutosaves`.
- `Store.DeletePost` has no condition: the API checks trash state under a per-story lock, but the engine could change the story in between. Add a conditional delete.
- `Store.DeleteMedia` ignores queued outbox work (the API checks it) and `ListPostVersions` has no limit.
- A status changed on the site after the last sync (for example the desk unpublishing a story) is kept when the writer sends again without changing the status; the writer gets a warning (lead decision).
- Contract: `ClockOffset` and `MediaByIDs` are optional interfaces on `wp.Client`; the image credit is not sent; `activity_log` rows can outlive a deleted profile; `ClaimOutbox` and `WakeOutbox` are unused.
- Site pictures from other hosts ignore the HTTP proxy setting; AVIF from sites is refused; a slow site can hold browser connections for about 15 s.
- `ClaimOutbox` does not increase `Attempts`; the sync engine must.
- Image files stay on disk when media or a profile is deleted, and a deleted image can still be a post's featured image (package G).
- `aiBaseUrl` can change while the stored AI key stays, which would send the key to a new host. Tie the key to its host (package H).
- A 171-character Hindi headline gets a slug cut to 26 characters by WordPress, measured on 6.8 and 7.2 (package E: Latin slug suggestion).
- Duplicate wording: `internal/api` has its own account warnings and `wp.AccountIssues` has the same. Keep one (package F).
- The companion plugin namespace is assumed to be `newsdesk/v1` (package I).

For milestone 4:
- Plugin notes cursor cap of 500 posts (package I row).
- The web mock must refuse what the service refuses; it cut an oversized limit down instead. Check the other mock routes the same way.
- A story the desk publishes is kept here as the writer's last version; the site's text is not fetched, because WordPress does not send it in the read-only form.
- The mock reports `hasCompanion` per profile differently from the service after reconnecting.
- Profile settings and the dashboard do not show the plugin panel; only health and the abilities list do.
- The test sites' application passwords were printed once in a working session's output while checking a file. All ten were replaced on 2026-12-11 and the old ones deleted; the editor's own "NewsDesk" password was not touched.

## WordPress behaviour the sync engine must handle

Measured by package B on 6.8 and 7.2.
- A post created with a date gets that date as its modified time, so a "modified since" cursor can skip or repeat it. Create a draft first, then update it.
- `ModifiedAfter` excludes the exact second. Overlap the cursor.
- `publish` on a scheduled post leaves it scheduled unless the current time is sent as `Date`.
- `future` with a past date, or one 30 seconds ahead, publishes at once.
- A draft's date is not a schedule. A pointer to a zero `Date` clears it.
- `total` counts posts the user cannot edit. Page by `total`, not by item count.
- With `context=edit`, lists leave out posts the account cannot edit (a contributor's published story), and a single read is refused with `rest_forbidden_context`. Read those with `context=view`, which has no raw text.
- WordPress's stored update data is empty or old when the host blocks wordpress.org. Use `last_checked` before calling anything up to date.
- WordPress deletes a contributor's slug on submit for review. Store the WordPress ID before that step.
- Trashing adds `__trashed` to the slug.
- WordPress strips scripts and iframes from authors' posts and may re-encode titles. Use the returned copy as the sync baseline.
- A media slug comes from the file name. Use unique ASCII names so an upload can be found after a lost connection.
- Creating a post or uploading is never repeated automatically. After `ErrOffline` it may exist, so look it up first.
- Certificate errors are not `ErrOffline`. Rate limiting (429) is.
