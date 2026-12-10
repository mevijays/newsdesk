# NewsDesk web UI

React, TypeScript, Vite and Tailwind CSS 4. The build in `dist/` is embedded in the Go program.

| Command | Does |
|---|---|
| `npm run dev:mock` | UI at http://127.0.0.1:5199 with a pretend service, no Go needed |
| `npm run dev` | UI only; `/api` calls fail unless you add a proxy |
| `npm run typecheck`, `npm test`, `npm run build` | Checks and production build |

## Mock service

Runs inside the page and replaces `fetch` for `/api`. State survives a reload and lasts until the tab closes.

Pick a starting point with a query parameter. Each one resets the state.

| Address | Starts with |
|---|---|
| `/?mock=empty` (default) | First launch, no profiles |
| `/?mock=several` | Four profiles: an editor, a Hindi site with a writer account, one that needs reconnecting, one whose site does not answer a refresh |
| `/?mock=signedout` | Every call answers 401 |
| `/?mock=stopped` | The service does not answer |

When creating a profile, words in the site address choose what happens. Use any ending, for example `blocked.example`.

| Address contains | Result |
|---|---|
| `blocked` | Blocking issue: application passwords are off |
| `insecure` | Blocking issue plus a warning |
| `offline` | Site not reachable; a refresh later also fails as offline |
| `warning` | Two warnings, connection allowed, writer account without image upload |
| `manual` | Manual mode. Any username works except one containing `wrong`. The pretend site shows a password to paste |
| `rejected`, `expired`, `failed` | Auto mode that ends that way after about 4 seconds |
| `waiting` | Auto mode that never finishes |
| `writer`, `hindi` | Connects as a writer account; `hindi` uses Hindi names |
| anything else | Auto mode, approved after about 4 seconds |

Use the browser's network tools to go offline and see the offline indicator.

The mock is loaded only when `import.meta.env.DEV` is true, so it is never part of a build.

## Layout

| Folder | Holds |
|---|---|
| `src/api` | Typed client (`api`, `request`, `ApiError`), types, mock |
| `src/ui` | Design system; import from `../ui` |
| `src/state` | `useApp()` for profiles and settings, `useProfile()` for the open profile |
| `src/shell` | Frames: `FrontPage` outside a profile, `Shell` and `Page` inside |
| `src/profiles` | Profile picker and connect flow |
| `src/pages` | Screens inside a profile |

Conventions:

- Colours come from the tokens in `src/index.css` (`bg-surface`, `text-soft`, `border-line`). They switch with the theme, so `dark:` is not needed.
- Decide what a user may do with `can(user, 'publish_posts')` from `src/lib/abilities.ts`, never from role names.
- The open profile is in the address (`/p/:profileId/...`), so two tabs can show two sites.
- Production has a strict Content-Security-Policy: no inline scripts, no `eval`, no scripts, styles or fonts from other hosts.
- `Avatar` shows initials instead of loading pictures from other hosts such as Gravatar, for privacy and offline use.
- Names and headlines may be in Hindi. Keep line height at 1.4 or more and set `dir="auto"`.
