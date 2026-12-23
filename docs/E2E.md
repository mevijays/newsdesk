# Browser end-to-end tests

The suite in `web/e2e/` drives the real app (the test build `bin/newsdesk-e2e`) in Microsoft Edge with Playwright, against the two Docker WordPress sites, and reads back what the sites have with wp-cli. It is the check that catches what unit tests and the mock server miss.

## Running it

Needs: Docker test sites up and seeded (`make wp-up wp-seed`, which writes `test/e2e/.state/sites.json`), Microsoft Edge installed, and for the AI tests Ollama with `qwen2.5:1.5b` on `http://localhost:11435` (compose profile `ai`).

```sh
make e2e                 # builds web and bin/newsdesk-e2e, then runs the suite
cd web && npm run e2e    # runs the suite against the existing bin/newsdesk-e2e
npx playwright test 05-publishing -g "6.8"   # one file, one site
npm run e2e:clean        # removes leftovers of earlier runs from both sites
npm run e2e:typecheck    # type check of the specs
```

- No browser is downloaded: Playwright drives the installed Edge (`channel: 'msedge'`). Install the package with `PLAYWRIGHT_SKIP_BROWSER_DOWNLOAD=1`.
- One worker, no retries. On a loaded Mac the whole suite takes about 7 to 15 minutes; limits are generous and no test depends on absolute timing.
- `E2E_HEADED=1` shows the browser. `E2E_KEEP=1` leaves the created posts on the sites for a look; clean them afterwards with `npm run e2e:clean`.
- `E2E_RUN_FIXME=1` also runs the tests marked as known bugs, to check a fix. They fail until the bug is fixed.
- `NEWSDESK_E2E_BIN`, `NEWSDESK_E2E_AI_URL` and `NEWSDESK_E2E_AI_MODEL` point the suite elsewhere.
- Results: `web/e2e/.report/index.html` (HTML report) and `web/e2e/.results/` (failure screenshots). Both are ignored by git.
- Without `sites.json` every test is skipped.

## How it stays safe

- Each spec file starts its own app with a fresh temporary `NEWSDESK_HOME` and the test build, whose master key is a file in that folder, so the real Keychain, `~/.newsdesk` and the user's own NewsDesk are never touched. The app is quit and its folder removed after the file, also when a test fails. If port 47615 is free the test app takes it; otherwise it gets a random port.
- Offline tests create `<home>/TEST-ONLY-offline`, which makes every request from the app to the sites fail like a lost network. Containers are never stopped.
- Application passwords are read from `sites.json` in `support/env.ts` and passed straight to the app; they are never printed or asserted on. Traces and videos are off (they would record the pasted password), the profile tests take no failure screenshots (the paste field shows the password as plain text), and the password field is cleared even when a step fails. After each run `npm run e2e` scans the report and results for every test password and fails if one is found.
- Profiles are deleted only while offline: deleting online revokes the account's application password on the site, which the other test suites share.
- Every post, image and tag a run creates starts with the run tag `e2e-<6 hex>` (titles, attachment titles, tag names). The global teardown checks no two posts of the run share a title (a duplicate from a resend), deletes everything with the tag on both sites with `wp post delete --force` (files, revisions, notes and meta go with it) and `wp term delete`, and checks the sites are back to 169 posts and 10 images. Other suites may add posts to the same sites at the same time, so a higher count is a warning; a lower one fails.
- Seeded posts are only read. The existing-story tests compare `post_content` and `post_modified` before and after opening a story; opening one on 7.2 can set the plugin's edit lock, which is post meta only.
- No WordPress users are created; the suite uses admin, editor, author, contributor and chief.

## What it covers

| File | Covers | Sites |
|---|---|---|
| 01-profiles | Create a profile through the UI with a pasted application password; a wrong password; a normal password caught before sending; an address that does not answer; Refresh details online and offline; rename and colour; switching between two profiles; delete | both |
| 02-writing | English story with heading, list, quote, table, link, YouTube embed, uploaded image with caption and alt text, category, new Hindi tag, featured image, summary, web address, all checked in `post_content` and terms; Hindi story with Latin slug suggestion; Hinglish story; word count; find and replace; focus mode; version history and restore | both |
| 03-images | Upload, describe (alt, caption, credit), crop to 16:9 and shrink to 800 px with the original kept, used in a story while offline, uploaded once with the story; size, alt and caption checked on the site | both |
| 04-preview | Offline preview at computer, tablet and phone widths | both |
| 05-publishing | Draft on the site, publish now, schedule (`future`, date in the site's time zone, GMT matches), contributor submit for review (`pending`), outbox while offline then sent once | both |
| 06-existing | Six seeded round-trip posts (plugin blocks, table, columns, embed, classic, pullquote) opened and closed: nothing sent, content and modified time unchanged | both |
| 07-approval | Contributor submits, chief returns with a note, contributor sees the note and resubmits, chief approves and publishes with a note, contributor sees Published and the approval | 7.2 |
| 08-dashboard-health | Site totals and local counts equal wp-cli counts; charts present; health as admin (versions, PHP, plugins, themes, signed-in users) and as editor (with the reason); 6.8 without the plugin shows what it would add | both / 7.2 / 6.8 |
| 09-offline | Whole offline session: Hindi story with new image and new tag published, Hinglish story scheduled, English draft saved then edited again; all sent once when back online, later edits not included | both |
| 10-themes | Dark and light: every main screen, background and heading contrast, no page errors | 7.2 |
| 11-ai | AI address and test connection, spelling suggestions (reject leaves the text, accept changes the found words only), rewrite shows a comparison and changes nothing until accepted | 7.2 + Ollama |
| 12-checklist-templates | Checklist in the publish, schedule and submit dialogs and in the side panel (featured image, alt text, category, headline length, broken link via the site, Fix buttons); every template kind in English and Hindi; leftover instructions flagged, replaced, story published without `[[` | both / 7.2 |
| 13-plugin | A local firewall in front of the site refuses `/wp-json/`, XML-RPC and the approval page: get a code from the real NewsDesk page in wp-admin, pair, connection test, send a Hindi story and sync without one refused request, be disconnected by the site, reconnect with a new code; code and key not in the log | 7.2 |

Tests marked as known bugs (`knownBug`, shown as fixme) document bugs found by the suite; see the milestone 4 report.

## What it does not cover

- The automatic connect flow on 7.2 (approve in WordPress and return to the app): only the pasted-password path is driven.
- Real keyboards and input methods for Hindi (text is typed as Unicode), real clipboard paste from Word or Google Docs, drag and drop of files, galleries.
- Safari, Firefox, Windows, screen readers. Edge on macOS only.
- The true theme preview on the site, WordPress's own scheduler firing (the Docker sites do not run WP-Cron by themselves), missed-schedule handling, conflicts between site and local edits (covered by the sync engine's tests).
- AI wording and quality: only behaviour is checked, with a 1.5B model.
- The launcher, single instance and login item (covered by Go tests).
