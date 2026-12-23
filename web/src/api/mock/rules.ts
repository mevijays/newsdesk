import type { Issue } from '../types'

// The service's checks of what it is sent, for the pretend service. Each mirrors a Go handler in
// internal/api; the messages are the service's own. parity.test.ts holds the table they are tested against.

export class Refused {
  constructor(
    readonly status: number,
    readonly code: string,
    readonly message: string,
    readonly issue?: Issue,
  ) {}
}

/** An answer with the service's status, for routes where the mock server's default differs. */
export const answer = (status: number, value?: unknown) => (value === undefined ? new Response(null, { status }) : Response.json(value, { status }))

export const invalid = (message: string) => new Refused(400, 'invalid', message)
const notValid = () => invalid('The request is not valid.')
const runes = (s: string) => [...s].length
const isObject = (v: unknown): v is Record<string, unknown> => typeof v === 'object' && v !== null && !Array.isArray(v)

/** As readJSON: one JSON object with known fields of the right kinds. Blobs (uploads) pass. */
export function body(b: unknown, kinds: Record<string, string>): Record<string, any> {
  if (b instanceof Blob) return b as never
  if (!isObject(b)) throw invalid('The request must be a JSON object.')
  for (const [k, v] of Object.entries(b)) {
    const kind = kinds[k]
    if (!kind) throw notValid()
    if (v === null || v === undefined) continue
    const ok =
      kind === 'any' ||
      (kind === 'int' ? Number.isInteger(v) : kind === 'time' ? typeof v === 'string' && !Number.isNaN(Date.parse(v)) : kind === 'ints' ? Array.isArray(v) && v.every(Number.isInteger) : kind === 'strings' ? Array.isArray(v) && v.every((x) => typeof x === 'string') : kind === 'object' ? isObject(v) : typeof v === kind)
    if (!ok) throw notValid()
  }
  return b
}

/** As query(): only the given names, each once, except names ending in "*". */
export function params(q: URLSearchParams, ...names: string[]) {
  for (const name of new Set(q.keys())) {
    if (names.includes(`${name}*`)) continue
    if (!names.includes(name)) throw invalid(`Unknown parameter "${name}".`)
    if (q.getAll(name).length > 1) throw invalid(`The parameter "${name}" may be given only once.`)
  }
}

/** As number(): an optional whole number between low and high. */
export function whole(q: URLSearchParams, name: string, low: number, high: number, otherwise: number) {
  const v = q.get(name)
  if (!v) return otherwise
  const n = /^[+-]?\d+$/.test(v) ? Number(v) : NaN
  if (!Number.isSafeInteger(n) || n < low || n > high) throw invalid(`The parameter "${name}" must be a whole number from ${low} to ${high}.`)
  return n
}

export function searchText(q: URLSearchParams) {
  const s = (q.get('search') ?? '').trim()
  if (runes(s) > 200) throw invalid('The search can have at most 200 characters.')
  return s
}

export const POST_STATUSES = ['draft', 'pending', 'future', 'publish', 'private', 'trash']
export const SYNC_STATES = ['local', 'dirty', 'queued', 'synced', 'conflict', 'error']
export const POST_FORMATS = ['standard', 'aside', 'chat', 'gallery', 'link', 'image', 'quote', 'status', 'video', 'audio']
const LIMITS = { offset: 1 << 30, id: 2 ** 53 }

/** GET /profiles/{id}/posts. */
export function postQuery(q: URLSearchParams) {
  params(q, 'status*', 'sync*', 'author', 'category', 'search', 'sort', 'asc', 'limit', 'offset')
  if (q.getAll('status').some((s) => !POST_STATUSES.includes(s))) throw invalid(`The status must be one of ${POST_STATUSES.join(', ')}.`)
  if (q.getAll('sync').some((s) => !SYNC_STATES.includes(s))) throw invalid(`The sync state must be one of ${SYNC_STATES.join(', ')}.`)
  const sort = q.get('sort')
  if (sort && !['updated', 'title', 'scheduled', 'published'].includes(sort)) throw invalid('Sort must be updated, title, scheduled or published.')
  return {
    asc: whole(q, 'asc', 0, 1, 0) === 1,
    author: whole(q, 'author', 1, LIMITS.id, 0),
    category: whole(q, 'category', 1, LIMITS.id, 0),
    limit: whole(q, 'limit', 1, 200, 50),
    offset: whole(q, 'offset', 0, LIMITS.offset, 0),
    search: searchText(q),
  }
}

/** Limit and offset of the picture library and of a story's history. */
export function pageQuery(q: URLSearchParams, defaultLimit: number, ...more: string[]) {
  params(q, 'limit', 'offset', ...more)
  return { limit: whole(q, 'limit', 1, 200, defaultLimit), offset: whole(q, 'offset', 0, LIMITS.offset, 0) }
}

/** Searches of the site's posts and pictures. */
export function siteQuery(q: URLSearchParams) {
  params(q, 'search', 'page')
  return { search: searchText(q), page: whole(q, 'page', 1, 10000, 1) }
}

const POST_FIELDS = {
  title: 'string', content: 'string', excerpt: 'string', slug: 'string', featuredMediaId: 'string',
  categories: 'ints', tags: 'strings', format: 'string', sticky: 'boolean', meta: 'any',
}

/** The fields of a story, as postFields.check. Returns them normalised. */
export function postFields(b: unknown, extra: Record<string, string> = {}): Record<string, any> {
  const f = { ...body(b, { ...POST_FIELDS, ...extra }) }
  for (const k of Object.keys(f)) if (f[k] === null) delete f[k] // as Go: null leaves a field as it is
  if (f.title !== undefined && runes(f.title) > 1000) throw invalid('The headline can have at most 1000 characters.')
  if (f.excerpt !== undefined && runes(f.excerpt) > 10000) throw invalid('The summary can have at most 10000 characters.')
  if (f.slug !== undefined) {
    f.slug = f.slug.trim()
    if (runes(f.slug) > 200) throw invalid('The web address name can have at most 200 characters.')
    if (/[\s/?#]/u.test(f.slug)) throw invalid('The web address name cannot contain spaces, /, ? or #. Use - between words.')
  }
  if (f.featuredMediaId !== undefined && f.featuredMediaId.length > 64) throw invalid("The featured image is not in this site's picture library.")
  if (f.categories !== undefined) {
    if (f.categories.some((c: number) => c <= 0)) throw invalid('A category is not valid.')
    f.categories = [...new Set<number>(f.categories)]
    if (f.categories.length > 100) throw invalid('A story can have at most 100 categories.')
  }
  if (f.tags !== undefined) {
    const out: string[] = []
    for (const raw of f.tags as string[]) {
      const t = raw.split(/\s+/u).filter(Boolean).join(' ')
      if (runes(t) > 200) throw invalid('A tag can have at most 200 characters.')
      if (t && !out.some((o) => o.toLowerCase() === t.toLowerCase())) out.push(t)
    }
    if (out.length > 100) throw invalid('A story can have at most 100 tags.')
    f.tags = out
  }
  if (f.format !== undefined && !POST_FORMATS.includes(f.format)) throw invalid(`The format must be one of ${POST_FORMATS.join(', ')}.`)
  if (f.meta !== undefined && (!isObject(f.meta) || JSON.stringify(f.meta).length > 64 << 10)) throw invalid('The extra fields must be a JSON object of at most 64 KB.')
  return f
}

export const notOwnPicture = () => invalid("The featured image is not in this site's picture library.")

/** PATCH /posts/{id}. */
export function postPatch(b: unknown) {
  const f = postFields(b, { revision: 'int', reason: 'string' })
  if (f.revision === undefined) throw invalid('The revision is missing.')
  f.reason ||= 'autosave'
  if (!['autosave', 'manual', 'before_ai'].includes(f.reason)) throw invalid('The reason must be autosave, manual or before_ai.')
  return f as Record<string, any> & { revision: number; reason: 'autosave' | 'manual' | 'before_ai' }
}

function when(status: string | undefined, scheduledAt: string | null | undefined) {
  if (status === 'future' && !scheduledAt) throw invalid('Choose when the story should appear.')
  if (status !== 'future' && scheduledAt) throw invalid('Only a scheduled story has a time. Choose schedule, or remove the time.')
  const year = scheduledAt ? new Date(scheduledAt).getUTCFullYear() : 2000
  if (year < 2000 || year > 9999) throw invalid('The time is not valid.')
}

/** POST /posts/{id}/submit. */
export function submitRequest(b: unknown) {
  const s = body(b, { revision: 'int', status: 'string', scheduledAt: 'time' })
  if (!(s.revision > 0)) throw invalid('The revision is missing.')
  if (!['draft', 'pending', 'future', 'publish', 'private'].includes(s.status)) throw invalid('The status must be draft, pending, future, publish or private.')
  when(s.status, s.scheduledAt)
  return s as { revision: number; status: 'draft' | 'pending' | 'future' | 'publish' | 'private'; scheduledAt?: string | null }
}

/** POST /posts/{id}/conflict. */
export function resolution(b: unknown) {
  const { choice } = body(b, { choice: 'string' })
  if (!['mine', 'theirs', 'copy'].includes(choice)) throw invalid('The choice must be mine, theirs or copy.')
  return choice as 'mine' | 'theirs' | 'copy'
}

export const removeRefusals = {
  notTrashed: () => new Refused(409, 'stale', 'Only a story in the trash can be removed for good.'),
  stillSending: () => new Refused(409, 'stale', 'This story is still on its way to the site. Remove it once that is done.'),
}

/** POST /posts/{id}/review. */
export function reviewDecision(b: unknown) {
  const d = body(b, { revision: 'int', approve: 'boolean', note: 'string', status: 'string', scheduledAt: 'time' })
  const note = (d.note ?? '').trim()
  if (!(d.revision > 0)) throw invalid('The revision is missing.')
  if (runes(note) > 2000) throw invalid('The note is too long. It can have up to 2,000 characters.')
  if (!d.approve && !note) throw invalid('Write a note for the writer before returning the story.')
  if (!d.approve && (d.status || d.scheduledAt)) throw invalid('A returned story goes back as a draft; it has no status or time.')
  if (d.approve && d.status !== 'publish' && d.status !== 'future') throw invalid('An approved story is published or scheduled.')
  when(d.status || undefined, d.scheduledAt)
  return { ...d, approve: !!d.approve, note } as { revision: number; approve: boolean; note: string; status?: 'publish' | 'future'; scheduledAt?: string | null }
}

/** POST /posts/{id}/notes. */
export function noteBody(b: unknown) {
  const text = (body(b, { body: 'string' }).body ?? '').trim()
  if (!text) throw invalid('The note is empty.')
  if (runes(text) > 2000) throw invalid('The note is too long. It can have up to 2,000 characters.')
  return text as string
}

/** As media.BaseName: the name without folders, odd characters or picture extension. */
export function baseName(raw: string) {
  let name = raw.slice(Math.max(raw.lastIndexOf('/'), raw.lastIndexOf('\\')) + 1)
  name = name.replace(/[‌‍]|\s|[\p{Cc}\p{Cf}<>:"/\\|?*]/gu, (c) => (/[‌‍]/.test(c) ? c : /\s/u.test(c) ? ' ' : ''))
  name = name.split(' ').filter(Boolean).join(' ')
  return name.replace(/\.(jpe?g|png|gif|webp)$/i, '')
}

/** PATCH /media/{id}. */
export function mediaPatch(b: unknown) {
  const m = { ...body(b, { altText: 'string', caption: 'string', credit: 'string', fileName: 'string' }) }
  for (const [k, max, what] of [['altText', 2000, 'The description'], ['caption', 5000, 'The caption'], ['credit', 500, 'The credit']] as const) {
    if (typeof m[k] !== 'string') continue
    m[k] = m[k].trim()
    if (runes(m[k]) > max) throw invalid(`${what} is too long.`)
  }
  if (typeof m.fileName === 'string' && !baseName(m.fileName)) throw invalid('Enter a file name.')
  return m as { altText?: string; caption?: string; credit?: string; fileName?: string }
}

export const fileNameFixed = () => new Refused(409, 'stale', 'The file name cannot change once the picture is on its way to the site.')

/** POST /media/{id}/edit. */
export function mediaEdit(b: unknown) {
  const e = body(b, { rotate: 'int', crop: 'object', maxSide: 'int' })
  if (e.rotate != null && (e.rotate % 90 !== 0 || e.rotate < 0 || e.rotate > 270)) throw invalid('Turn by 0, 90, 180 or 270 degrees.')
  if (e.crop != null) {
    const c = e.crop as Record<string, unknown>
    const keys = Object.keys(c).map((k) => k.toLowerCase()) // Go matches field names without case
    if (keys.some((k) => !['x', 'y', 'width', 'height'].includes(k)) || Object.values(c).some((v) => v !== null && !Number.isInteger(v))) throw notValid()
    const { x, y, width, height } = Object.fromEntries(Object.entries(c).map(([k, v]) => [k.toLowerCase(), v])) as Record<string, number | null | undefined>
    if (x == null || y == null || width == null || height == null) throw invalid('A crop needs x, y, width and height.')
    if (x < 0 || y < 0 || width < 1 || height < 1 || width > 1 << 16 || height > 1 << 16 || x > 1 << 16 || y > 1 << 16) throw invalid('The crop must lie inside the picture.')
  }
  if (e.maxSide != null && (e.maxSide < 16 || e.maxSide > 2560)) throw invalid('The longest side must be from 16 to 2560 pixels.')
  if (!e.rotate && !e.crop && !e.maxSide) throw invalid('Choose how to change the picture.')
  return e as { rotate?: number; crop?: { x: number; y: number; width: number; height: number }; maxSide?: number }
}

export const MAX_UPLOAD = 50 << 20
export const uploadTooLarge = () => new Refused(413, 'invalid', 'This picture is larger than 50 MB. Make it smaller in a picture program and add it again.')

/** GET /profiles/{id}/terms. */
export function taxonomy(q: URLSearchParams) {
  params(q, 'taxonomy')
  const t = q.get('taxonomy')
  if (t !== 'category' && t !== 'post_tag') throw invalid('The taxonomy must be category or post_tag.')
  return t
}

// Profiles and settings. server.ts (the lead's) should call these; see the report of package O.

/** POST /profiles/check and /profiles/connect: the address. */
export function siteAddress(raw: unknown) {
  const url = typeof raw === 'string' ? raw.trim() : ''
  if (!url || url.length > 2000) throw invalid('Enter the address of the site.')
  return url
}

/** PATCH /profiles/{id}: only the name and the colour. */
export function profilePatch(b: unknown) {
  const p = { ...body(b, { label: 'string', color: 'string' }) }
  if (typeof p.label === 'string') {
    p.label = p.label.trim()
    if (runes(p.label) > 100) throw invalid('The name can have at most 100 characters.')
  }
  if (typeof p.color === 'string' && !/^[#a-zA-Z0-9-]{0,32}$/.test(p.color)) throw invalid('The colour is not valid.')
  if (p.label === '') throw invalid('Enter a name.')
  for (const k of Object.keys(p)) if (p[k] === null) delete p[k]
  return p as { label?: string; color?: string }
}

/** POST /profiles/connect/{id}/manual. */
export function manualSignIn(b: unknown) {
  const m = body(b, { username: 'string', appPassword: 'string' })
  const username = (m.username ?? '').trim()
  const appPassword = (m.appPassword ?? '').replace(/\s/g, '')
  if (!username || !appPassword) throw invalid('Enter the username and the application password.')
  return { username, appPassword }
}

/** POST /profiles/pair. */
export function connectionCode(b: unknown) {
  const m = body(b, { code: 'string', url: 'string', label: 'string', color: 'string', profileId: 'string' })
  const code = (m.code ?? '').replace(/\s/g, '')
  if (!code) throw invalid('Enter the connection code.')
  return { ...m, code } as { code: string; url?: string; label?: string; color?: string; profileId?: string }
}

function privateHost(host: string) {
  const h = host.replace(/^\[|\]$/g, '').toLowerCase().replace(/\.$/, '')
  if (/^(127\.|10\.|192\.168\.|172\.(1[6-9]|2\d|3[01])\.)/.test(h) || h === '::1' || /^f[cd]/.test(h) && h.includes(':')) return true
  return ['.localhost', '.local', '.internal', '.home.arpa'].some((s) => `.${h}`.endsWith(s))
}

/** As cleanAIBaseURL: "" when empty. */
export function aiAddress(raw: string) {
  const s = raw.trim().replace(/\/+$/, '')
  if (!s) return ''
  let u: URL
  try {
    u = new URL(s)
  } catch {
    throw invalid('Enter the full AI address, such as https://host/v1.')
  }
  if ((u.protocol !== 'http:' && u.protocol !== 'https:') || !u.hostname || s.length > 500) throw invalid('Enter the full AI address, such as https://host/v1.')
  if (u.username || u.password) throw invalid('The AI address must not contain a user name or password.')
  if (/[?#]/.test(s)) throw invalid('The AI address must not contain ? or #.')
  if (u.protocol === 'http:' && !privateHost(u.hostname))
    throw invalid('The AI address must start with https://. Plain http is only allowed for this computer and private network addresses such as 192.168.1.20.')
  return s
}

/** PATCH /settings. */
export function settingsPatch(b: unknown) {
  const s = { ...body(b, { theme: 'string', missedSchedule: 'string', checkWordPressOrg: 'boolean', startAtLogin: 'boolean', aiBaseUrl: 'string', aiModel: 'string', autosaveHistoryDays: 'int', checkUpdates: 'boolean' }) }
  for (const k of Object.keys(s)) if (s[k] === null) delete s[k]
  if (s.theme !== undefined && !['system', 'light', 'dark'].includes(s.theme)) throw invalid('The theme must be system, light or dark.')
  if (s.missedSchedule !== undefined && !['ask', 'publish'].includes(s.missedSchedule)) throw invalid('Missed schedule must be ask or publish.')
  if (s.aiBaseUrl !== undefined) s.aiBaseUrl = aiAddress(s.aiBaseUrl)
  if (s.aiModel !== undefined) {
    s.aiModel = s.aiModel.trim()
    if (s.aiModel.length > 200) throw invalid('The AI model name is too long.')
  }
  if (s.autosaveHistoryDays !== undefined && (s.autosaveHistoryDays < 1 || s.autosaveHistoryDays > 3650)) throw invalid('Autosave history must be between 1 and 3650 days.')
  return s
}

// AI.

/** PUT /settings/ai-key. Whether an address is saved is checked after. */
export function aiKey(b: unknown) {
  const key = (body(b, { key: 'string' }).key ?? '').trim()
  if (!key) throw invalid('Enter the key. To remove the stored key, use Remove.')
  if (key.length > 4096 || /[\r\n\0]/.test(key)) throw invalid('This does not look like an AI key.')
  return key as string
}

/** POST /ai/test. */
export function aiTest(b: unknown) {
  const t = body(b, { baseUrl: 'string', model: 'string', key: 'string' })
  const baseUrl = aiAddress(t.baseUrl ?? '')
  if (!baseUrl) throw invalid('Enter the AI address.')
  if ((t.model ?? '').length > 200 || (t.key ?? '').length > 4096) throw invalid('The model name or key is too long.')
  return { baseUrl, model: (t.model ?? '').trim(), key: (t.key ?? '').trim() }
}

/** GET /ai/usage. Like the service, other parameters are not looked at. */
export function aiUsageDays(q: URLSearchParams) {
  const v = q.get('days')
  if (!v) return 30
  const n = /^[+-]?\d+$/.test(v) ? Number(v) : NaN
  if (!(n >= 1 && n <= 3650)) throw invalid('Days must be between 1 and 3650.')
  return n
}

const LANGUAGES = ['', 'auto', 'en', 'hi', 'hinglish']
const MODES = ['shorter', 'longer', 'simpler', 'formal', 'headlines', 'summary']

/** POST /ai/review. */
export function aiReview(b: unknown) {
  const r = body(b, { postId: 'string', language: 'string', title: 'string', paragraphs: 'any' })
  if (!LANGUAGES.includes(r.language ?? '')) throw invalid('The language must be auto, en, hi or hinglish.')
  const paragraphs = r.paragraphs ?? []
  if (!Array.isArray(paragraphs) || paragraphs.some((p) => !isObject(p) || Object.keys(p).some((k) => k !== 'key' && k !== 'text'))) throw notValid()
  if (paragraphs.length > 5000 || (r.postId ?? '').length > 100) throw invalid('The story has too many paragraphs.')
  const seen = new Set(['title'])
  for (const p of paragraphs as { key?: string }[]) {
    if (!p.key || p.key.length > 100 || seen.has(p.key)) throw invalid('Each paragraph needs its own key.')
    seen.add(p.key)
  }
  return r
}

/** POST /ai/rewrite. */
export function aiRewrite(b: unknown) {
  const r = body(b, { postId: 'string', language: 'string', mode: 'string', text: 'string', context: 'string' })
  if (!MODES.includes(r.mode)) throw invalid('The rewrite mode is not known.')
  if (!LANGUAGES.includes(r.language ?? '')) throw invalid('The language must be auto, en, hi or hinglish.')
  if (!(r.text ?? '').trim()) throw invalid('There is no text to rewrite.')
  if ((r.postId ?? '').length > 100) throw invalid('The story ID is too long.')
  return r
}

/** GET /profiles/{id}/stats. */
export function statsDays(q: URLSearchParams) {
  const v = q.get('days')
  if (!v) return 30
  const n = Number(v)
  if (![7, 30, 90].includes(n) || !/^[+-]?\d+$/.test(v)) throw invalid('Choose 7, 30 or 90 days.')
  return n
}

// Updates (milestone 5): internal/api/updates.go.

/** POST /updates/dismiss: a release version such as 1.3.0 or v1.3. */
export function updateVersion(b: unknown) {
  const v = body(b, { version: 'string' }).version
  if (typeof v !== 'string' || !/^v?[0-9]{1,9}\.[0-9]{1,9}(\.[0-9]{1,9})?$/.test(v)) throw invalid('The version is not valid.')
  return v
}

/** POST /updates/check: refused while turned off, and within a minute of the last check. */
export const CHECK_GAP_MS = 60_000
export const updateRefusals = {
  off: () => new Refused(409, 'updates_off', 'Checking for new versions is turned off. Turn it on first.'),
  tooSoon: () => new Refused(429, 'too_soon', 'NewsDesk checked a moment ago. Try again in a minute.'),
  offline: () => new Refused(503, 'offline', 'NewsDesk could not check for a new version just now. It will try again tomorrow.'),
}
