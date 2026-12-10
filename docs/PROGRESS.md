# Progress

A package is **done** only after the lead has run its checks. Plan: [IMPLEMENTATION_PLAN.md](IMPLEMENTATION_PLAN.md).

| Package | Owner | State | Evidence | Open issues |
|---|---|---|---|---|
| M0 Foundation | lead | done | Builds for macOS and Windows, Intel and ARM. WordPress 6.8 and 7.2 test sites accept application passwords over HTTP and HTTPS. | Windows builds not run on Windows |
| Test data | lead | done | Local Docker WordPress is used for all tests (user decision, 2026-12-10); the copy of vishwakarmakiran.com on devk8s was dropped. Each site has 169 posts and 10 images in English, Hindi and Hinglish, with classic, plugin-block, table, embed and column posts for round-trip tests. | |
| A. Store and secrets | agent A | done | Lead reran tests with the race detector: pass, coverage 90% and 88%. Lead read the migration, locking, outbox and encryption code. | Real macOS Keychain and Windows not exercised yet |
| B. WordPress client | agent B | in progress | | |
| C. Desktop shell and local API | agent C | reviewed | Lead reran tests with the race detector, including real two-launcher and crash tests: pass. Lead read the security, connect and launcher code. | Windows not run; macOS app bundle, Keychain and login item not exercised |
| D. UI shell | agent D | done | Lead reran type check, 113 tests and build: pass. Lead viewed first launch, profiles, dashboard, settings and the connect flow with mock data, in light and dark. | Approval tab not yet opened in a real Chrome, Safari or Edge; not viewed on Windows |
| E to G (milestone 2) | | not started | | |
| H to K (milestone 3) | | not started | | |
| L, M (milestone 4) | | not started | | |
| Release (milestone 5) | | not started | | |

## Wiring agreed between packages

```go
store.Open(ctx, path string) (*store.DB, error)      // implements core.Store; runs migrations; (*DB).SQL() *sql.DB
secrets.New(db *sql.DB, keys secrets.KeyStore) *secrets.Vault   // implements core.Secrets
secrets.OSKeyStore() secrets.KeyStore                // macOS Keychain or Windows Credential Manager
wp.New(wp.Options{HTTPClient, UserAgent}) *wp.Client // implements core.WordPress
api.New(api.Deps{Store, Secrets, WordPress, UI fs.FS, ...}) // http.Handler plus lifecycle hooks
```

`NEWSDESK_HOME` overrides the data folder (default `~/.newsdesk`). Tests must always set it to a temporary folder.

## Carried forward

For milestone 2 (package F unless noted):
- `SaveProfile` overwrites the whole row, so the API and sync engine could undo each other's `LastUsedAt` and `LastSyncAt`. Add a narrow update method.
- Nothing removes finished outbox items. Add pruning.
- `ClaimOutbox` does not increase `Attempts`; the sync engine must.
- Image files stay on disk when media or a profile is deleted, and a deleted image can still be a post's featured image (package G).
- `aiBaseUrl` can change while the stored AI key stays, which would send the key to a new host. Tie the key to its host (package H).
- Search indexes `Content`, not `Doc`, so the editor must save both (package E).
- A 171-character Hindi headline gets a slug cut to 26 characters by WordPress, measured on 6.8 and 7.2 (package E: Latin slug suggestion).
