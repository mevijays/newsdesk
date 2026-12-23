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

`several` also fills the Harbour Post (editor) and जनपद समाचार (writer) with English, Hindi and Hinglish stories in every state: local drafts, in review, scheduled, published, changed but not sent, waiting to be sent, private, trash, and these problems:

| Story | Problem |
|---|---|
| “Ferry fares to rise…” | Changed on both sides (open it, then Compare versions) |
| “Heritage walk…” | Missed schedule |
| “Market fire…” | Deleted on the site |
| “Photo essay…” | An image file is missing |
| Hindi story in review | The account may not publish |

Add flags after a comma to `several`, for example `/p/p-harbour/stories?mock=several,offline,slow`:

| Flag | Effect |
|---|---|
| `offline` | Sites do not answer: sending waits, “Find on site” and “On the site” explain why |
| `slow` | Each send takes 25 seconds instead of 2.5 |
| `stale` | A story you open is changed “in another window” 6 seconds later. Type meanwhile to get the choice between versions; leave it alone to see a quiet reload |
| `flaky` | NewsDesk stops answering 20 to 50 seconds after the start, then comes back. Type in a story during that time |
| `large` | 10,000 more stories in the Harbour Post |
| `update` | A newer NewsDesk release exists: the notice shows under the top bar and in Settings |
| `noupdates` | A build without the update check: no notice, and no switch in Settings |

Images are drawn in the page. The mock swaps `/api/.../file` and site image addresses in `<img>` and preview frames for local `blob:` and `data:` pictures, so cropping, turning and uploads show real results.

When creating a profile, words in the site address choose what happens. Use any ending, for example `blocked.example`.

| Address contains | Result |
|---|---|
| `blocked` | Blocking issue: application passwords are off |
| `insecure` | Blocking issue plus a warning |
| `offline` | Site not reachable; a refresh later also fails as offline |
| `warning` | Two warnings, connection allowed, writer account without image upload |
| `manual` | Manual mode. Any username works except one containing `wrong`. The pretend site shows a password to paste |
| `firewall` | The site's firewall refuses the link that returns to NewsDesk, so it falls back to manual mode with a note |
| `plugin` | The site has the NewsDesk plugin: connect with a code from the pretend site. A code with `used` in its last part is refused |
| `pluginonly` | As `plugin`, and the way without it is not possible |
| `nopictures` | With `plugin`: connects, but the connection test fails for pictures |
| `nowayin` | Blocking issue: the site blocks apps. NewsDesk suggests the plugin |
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
| `src/pages` | Dashboard and other single screens inside a profile |
| `src/stories` | Stories: list, story screen, comparing versions, saving (`saver.ts`), publishing choices, emergency copies |
| `src/media` | Image library, details, cropper, uploads, the picker dialog |
| `src/outbox` | What waits for the site |
| `src/state/sync.tsx` | One `GET /sync` poller per profile; `useLive` reloads data when `change` moves |

The editor lives in `src/editor` and is named in one place, `src/stories/editor.ts`. Screens that use it are loaded with `React.lazy`, so it is a separate chunk.

Saving a story (`src/stories/saver.ts`): about 1 s after typing stops and at least every 10 s, never during IME composition, one request at a time with the latest revision, only changed fields. Leaving the screen, the tab losing focus or the page closing saves at once (with `keepalive`). Text that could not be stored is kept in `localStorage` under `newsdesk.rescue.*` and offered when the story opens again.

Conventions:

- Colours come from the tokens in `src/index.css` (`bg-surface`, `text-soft`, `border-line`). They switch with the theme, so `dark:` is not needed.
- Decide what a user may do with `can(user, 'publish_posts')` from `src/lib/abilities.ts`, never from role names.
- The open profile is in the address (`/p/:profileId/...`), so two tabs can show two sites.
- Production has a strict Content-Security-Policy: no inline scripts, no `eval`, no scripts, styles or fonts from other hosts.
- `Avatar` shows initials instead of loading pictures from other hosts such as Gravatar, for privacy and offline use.
- Names and headlines may be in Hindi. Keep line height at 1.4 or more and set `dir="auto"`.
