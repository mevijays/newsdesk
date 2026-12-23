// Mirrors internal/core/types.go and contracts/openapi.yaml. Change all three together.

export type Severity = 'error' | 'warning'

export interface Issue {
  code: string
  severity: Severity
  title: string
  detail: string
  fix: string
}

export interface RemoteUser {
  id: number
  username: string
  displayName: string
  avatarUrl: string
  roles: string[]
  capabilities: Record<string, boolean>
}

export interface Profile {
  id: string
  label: string
  color: string
  siteUrl: string
  restUrl: string
  siteName: string
  timezone: string
  gmtOffset: number
  wpVersion: string
  hasCompanion: boolean
  user: RemoteUser
  status: 'connected' | 'needs_reconnect'
  /** plugin: through the NewsDesk plugin; password: with an application password. */
  connection: 'plugin' | 'password'
  createdAt: string
  lastUsedAt: string | null
  lastSyncAt: string | null
}

export interface SiteCheck {
  ok: boolean
  siteUrl: string
  restUrl: string
  siteName: string
  timezone: string
  gmtOffset: number
  wpVersion: string
  hasCompanion: boolean
  /** Empty when only the plugin can connect. */
  authorizeUrl: string
  autoReturn: boolean
  /** The page in WordPress that gives connection codes. Empty without the NewsDesk plugin. */
  pairUrl: string
  issues: Issue[]
}

/** One part of the test of a connection through the plugin. */
export interface ConnectionCheck {
  id: 'read' | 'story' | 'image'
  ok: boolean
  issue: Issue | null
}

export interface Connection {
  id: string
  state: 'pending' | 'complete' | 'rejected' | 'failed' | 'expired'
  mode: 'auto' | 'manual' | 'plugin'
  authorizeUrl: string
  /** The approval link without a return address, for pasting the password. */
  manualUrl: string
  /** The site refused the link with a return address, so the connection uses manual mode. */
  returnBlocked?: boolean
  check?: SiteCheck
  profile?: Profile
  issue?: Issue
}

export interface Settings {
  theme: 'system' | 'light' | 'dark'
  missedSchedule: 'ask' | 'publish'
  checkWordPressOrg: boolean
  startAtLogin: boolean
  activeProfileId: string
  aiBaseUrl: string
  aiModel: string
  aiKeySet: boolean
  autosaveHistoryDays: number
  /** Ask GitHub once a day whether a newer NewsDesk exists. On by default. */
  checkUpdates: boolean
}

export interface Bootstrap {
  version: string
  profiles: Profile[]
  settings: Settings
}

export type PostStatus = 'draft' | 'pending' | 'future' | 'publish' | 'private' | 'trash'
export type SyncState = 'local' | 'dirty' | 'queued' | 'synced' | 'conflict' | 'error'

/** What the user changes, through PATCH. */
export interface PostFields {
  title: string
  /** WordPress block markup. Missing in lists and when empty. */
  content?: string
  excerpt: string
  slug: string
  featuredMediaId: string
  categories: number[]
  tags: string[]
  format: string
  sticky: boolean
  meta: PostMeta
}

export interface PostMeta {
  language?: 'auto' | 'en' | 'hi' | 'hinglish'
  [key: string]: unknown
}

/** status is what the story has, or will have once it is sent; remoteStatus is what the site has now. */
export interface Post extends PostFields {
  id: string
  profileId: string
  wpId: number
  status: PostStatus
  remoteStatus: PostStatus | ''
  scheduledAt: string | null
  authorId: number
  authorName: string
  link: string
  wordCount: number
  syncState: SyncState
  syncIssue: Issue | null
  remoteModified: string | null
  publishedAt: string | null
  createdAt: string
  updatedAt: string
  revision: number
}

export interface PostPage {
  items: Post[]
  total: number
}

export interface PostCounts {
  status: Partial<Record<PostStatus, number>>
  sync: Partial<Record<SyncState, number>>
}

export interface SubmitRequest {
  revision: number
  status: Exclude<PostStatus, 'trash'>
  scheduledAt?: string | null
}

export interface PostVersion {
  id: number
  postId: string
  title: string
  content?: string
  reason: 'autosave' | 'manual' | 'before_sync' | 'before_ai' | 'conflict'
  createdAt: string
}

export interface RemotePost {
  id: number
  title: string
  content: string
  excerpt: string
  slug: string
  status: string
  date: string
  modified: string
  authorId: number
  featuredMedia: number
  categories: number[] | null
  tags: number[] | null
  format: string
  sticky: boolean
  link: string
}

export interface Conflict {
  mine: Post
  theirs: RemotePost
  base: RemotePost | null
}

export interface Media {
  id: string
  profileId: string
  wpId: number
  sha256: string
  fileName: string
  mime: string
  width: number
  height: number
  size: number
  altText: string
  caption: string
  credit: string
  remoteUrl: string
  uploadState: 'local' | 'queued' | 'uploaded' | 'error'
  createdAt: string
}

export interface SiteMedia {
  wpId: number
  mediaId: string
  sourceUrl: string
  thumbUrl: string
  slug: string
  fileName: string
  mime: string
  width: number
  height: number
  altText: string
  caption: string
  date: string
}

export interface SitePost {
  wpId: number
  postId: string
  title: string
  status: string
  date: string
  modified: string
  link: string
}

export interface Term {
  profileId: string
  wpId: number
  taxonomy: 'category' | 'post_tag'
  name: string
  slug: string
  parentId: number
  count: number
}

export interface SyncStatus {
  online: boolean
  syncing: boolean
  lastSyncAt: string | null
  queued: number
  attention: number
  issue: Issue | null
  change: string
}

export interface OutboxEntry {
  id: number
  profileId: string
  postId: string
  action: 'save_post' | 'trash_post'
  state: 'queued' | 'running' | 'blocked'
  attempts: number
  nextAttemptAt: string
  lastError: string
  createdAt: string
  post: Post | null
}

export interface ApiErrorBody {
  error: { code: string; message: string; issue?: Issue }
}

// Milestone 3. Mirrors internal/core/site.go and internal/core/services.go.

export interface SiteComponent {
  slug: string
  name: string
  version: string
  active: boolean
  update: string
  /** Milestone 4: whether `update` can be trusted for this one; always sent by the service. */
  updateKnown?: boolean
  /** Milestone 4: the author as WordPress shows it, when read from core REST. */
  author?: string
}

export interface SiteUser {
  id: number
  displayName: string
  roles: string[]
  avatarUrl: string
  lastSeen: string | null
  loginAt: string | null
  sessions: number
}

export interface SiteHealth {
  takenAt: string
  source: 'companion' | 'rest'
  wpVersion: string
  wpUpdate: string
  phpVersion: string
  plugins: SiteComponent[] | null
  themes: SiteComponent[] | null
  updatesKnown: boolean
  users: SiteUser[] | null
  issues: Issue[] | null
}

export interface NamedCount {
  id: number
  name: string
  count: number
}

export interface SiteStats {
  takenAt: string
  days: number
  totals: Record<string, number> | null
  perDay: { day: string; count: number }[]
  perAuthor: NamedCount[]
  perCategory: NamedCount[]
  partial: boolean
  issues: Issue[] | null
}

export interface PostLock {
  known: boolean
  held: boolean
  userId: number
  name: string
  since: string | null
}

/** In Post.meta.seo; sent to the site only when it has the companion plugin. */
export interface SEOFields {
  plugin: 'yoast' | 'rankmath' | 'none'
  title: string
  description: string
  focusKeyword: string
}

export interface RemoteRevision {
  id: number
  authorId: number
  date: string
  title: string
  content: string
  excerpt: string
}

export type NoteKind = 'note' | 'returned' | 'approved'

export interface ReviewNote {
  id: number
  postId: string
  remoteId: number
  authorId: number
  authorName: string
  kind: NoteKind
  body: string
  createdAt: string
}

export interface ReviewDecision {
  revision: number
  approve: boolean
  status?: 'publish' | 'future'
  scheduledAt?: string | null
  note: string
}

export type StoryLanguage = 'auto' | 'en' | 'hi' | 'hinglish'

export interface AITest {
  ok: boolean
  model: string
  reply: string
  millis: number
  models: string[] | null
  issue: Issue | null
}

export interface AIParagraph {
  key: string
  text: string
}

export interface AIReviewRequest {
  postId: string
  language: StoryLanguage
  title: string
  paragraphs: AIParagraph[]
}

/** Offsets are JavaScript string indexes into the paragraph's text; key "title" is the headline. */
export interface AISuggestion {
  id: string
  key: string
  start: number
  end: number
  find: string
  replace: string
  kind: 'spelling' | 'grammar' | 'clarity' | 'style'
  reason: string
}

export interface AIReview {
  suggestions: AISuggestion[]
  dropped: number
  model: string
}

export type RewriteMode = 'shorter' | 'longer' | 'simpler' | 'formal' | 'headlines' | 'summary'

export interface AIRewriteRequest {
  postId: string
  language: StoryLanguage
  mode: RewriteMode
  text: string
  context: string
}

export interface AIRewrite {
  text: string
  options: string[] | null
  warnings: Issue[] | null
  model: string
}

/** One line of the POST /api/ai/rewrite answer (newline-delimited JSON). */
export type AIRewriteLine = { chunk: string } | { done: AIRewrite } | { error: ApiErrorBody['error'] }

export interface AIUsage {
  since: string
  runs: number
  failed: number
  inputTokens: number
  outputTokens: number
  byAction: Record<string, number>
}

// Milestone 4: links checked before publishing (POST /api/links/check).

export const MAX_LINK_CHECK = 50

export type LinkProblem = '' | 'not_found' | 'server' | 'no_answer' | 'bad_url' | 'unchecked'

export interface LinkCheck {
  url: string
  /** A reader would most likely reach the page. */
  ok: boolean
  /** Last HTTP status; 0 when none came. */
  status: number
  /** 'unchecked': the site refuses checks (401, 403, 429); not shown as broken. */
  problem: LinkProblem
  /** After redirects; '' when the same as url. */
  finalUrl: string
}

// Milestone 5: the notice of a newer NewsDesk release (GET /api/updates). The routes answer 404
// in builds without an update repository and in development builds: then nothing is shown.

export interface UpdateStatus {
  /** Settings.checkUpdates. */
  enabled: boolean
  /** The running version. */
  current: string
  /** Set only while a release newer than current is known and checking is on. Without a leading "v". */
  latest?: string
  /** The release title as plain text, at most 80 letters. */
  name?: string
  /** Always https://github.com/<repository>/releases/... */
  url?: string
  publishedAt?: string
  /** The last answer from GitHub. */
  checkedAt?: string
  /** "Not now" was chosen for latest or a newer version. */
  dismissed: boolean
}
