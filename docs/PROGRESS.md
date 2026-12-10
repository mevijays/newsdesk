# Progress

A package is **done** only after the lead has run its checks. Plan: [IMPLEMENTATION_PLAN.md](IMPLEMENTATION_PLAN.md).

| Package | Owner | State | Evidence | Open issues |
|---|---|---|---|---|
| M0 Foundation | lead | done | Builds for macOS and Windows, Intel and ARM. WordPress 6.8 and 7.2 test sites accept application passwords over HTTP and HTTPS. | Windows builds not run on Windows |
| A. Store and secrets | agent A | in progress | | |
| B. WordPress client | agent B | in progress | | |
| C. Desktop shell and local API | agent C | in progress | | |
| D. UI shell | agent D | in progress | | |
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
