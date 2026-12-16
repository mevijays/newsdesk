// Stories, images and sending for the pretend service. A small stand-in for the sync engine:
// submitted stories wait in the outbox, are "sent" after a moment, and come back as synced.
import type { Issue, Media, OutboxEntry, Post, PostStatus, PostVersion, Profile, RemotePost, SiteMedia, SitePost, Term } from '../types'
import * as R from './rules'
import { Refused } from './rules'
import * as seed from './seed'

/** "update": a newer NewsDesk release exists; "noupdates": a build without the update check. */
export type Flag = 'offline' | 'slow' | 'stale' | 'flaky' | 'large' | 'update' | 'noupdates'

type MockPost = Post & { content: string; theirs?: RemotePost; sentRevision?: number }

export interface Desk {
  posts: MockPost[]
  versions: Record<string, PostVersion[]>
  media: Media[]
  siteMedia: SiteMedia[]
  sitePosts: SitePost[]
  terms: Term[]
  outbox: (OutboxEntry & { startedAt?: number })[]
  change: number
  lastSyncAt: string | null
  next: number
  /** Stories already changed "in another window" by the stale simulation. */
  touched: string[]
}

export { Refused }
const notFound = () => new Refused(404, 'not_found', 'That item no longer exists.')
const stale = () => new Refused(409, 'stale', 'This story was changed somewhere else.')

const iso = (ms: number) => new Date(ms).toISOString()
const hours = (h: number) => Date.now() - h * 3_600_000
const blocks = (paragraphs: string[]) =>
  paragraphs.map((p) => `<!-- wp:paragraph -->\n<p>${p}</p>\n<!-- /wp:paragraph -->`).join('\n\n')
const countWords = (html: string) => html.replace(/<[^>]+>/g, ' ').split(/\s+/).filter((w) => /[\p{L}\p{N}]/u.test(w)).length

export const issueFor = (code: string): Issue =>
  ({
    missed_schedule: {
      code, severity: 'error', title: 'The publishing time passed while the story was waiting',
      detail: 'NewsDesk could not reach the site before the time you chose.', fix: 'Publish it now, or choose a new time.',
    },
    remote_gone: {
      code, severity: 'error', title: 'This story was deleted on the site',
      detail: 'Someone moved it to the trash in WordPress, so your changes have nowhere to go.', fix: 'Keep your text as a new draft, or move this copy to the trash too.',
    },
    media_missing: {
      code, severity: 'error', title: 'An image in this story is missing',
      detail: 'One picture has no file on this computer any more, so the story cannot be sent.', fix: 'Remove the picture from the story, or add it again from the image library.',
    },
    not_published: {
      code, severity: 'error', title: 'WordPress did not publish the story at the set time',
      detail: 'The site’s scheduler did not run. This happens on sites with few visitors.', fix: 'Publish it now. Ask your administrator to set up a real server cron.',
    },
    no_publish_capability: {
      code, severity: 'error', title: 'Your account may not publish on this site',
      detail: 'The site refused to publish this story for you.', fix: 'Submit it for review. An editor will publish it.',
    },
    rejected: {
      code, severity: 'error', title: 'The site refused this story',
      detail: 'WordPress said: the headline is too long.', fix: 'Shorten the headline and try again.',
    },
    unreachable: {
      code, severity: 'warning', title: 'The site is not answering',
      detail: 'Your work is safe here and will be sent when the site answers again.', fix: 'Check your internet connection.',
    },
    conflict: {
      code, severity: 'warning', title: 'Changed on the site and here',
      detail: 'Someone edited this story on the site after you last sent it. Nothing has been overwritten.', fix: 'Compare the two versions and choose.',
    },
  } as Record<string, Issue>)[code] ?? { code, severity: 'error', title: 'Something went wrong while sending', detail: '', fix: 'Try again.' }

function makePost(profileId: string, id: string, s: seed.StorySeed, authors: Record<number, string>, host: string, wpId: number): MockPost {
  const [status, syncState] = s.state.split('/') as [PostStatus, Post['syncState']]
  const onSite = syncState !== 'local'
  const updated = hours(s.hoursAgo)
  const content = blocks(s.paragraphs)
  const future = status === 'future'
  const scheduledAt = future ? iso(s.issue ? hours(2) : Date.now() + 20 * 3_600_000) : null
  const slug = s.title.toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-|-$/g, '').slice(0, 50)
  return {
    id, profileId, wpId: onSite ? wpId : 0, title: s.title, content, excerpt: '', slug: onSite ? slug : '',
    featuredMediaId: s.image !== undefined ? `${profileId}.m${s.image + 1}` : '', categories: s.categories ?? [], tags: s.tags ?? [],
    format: 'standard', sticky: false, meta: { language: s.language ?? 'auto' },
    status, remoteStatus: onSite ? (syncState === 'queued' ? 'draft' : status === 'trash' ? 'draft' : status) : '',
    scheduledAt, authorId: s.author ?? 7, authorName: authors[s.author ?? 7] ?? 'Asha Menon',
    link: onSite ? `https://${host}/${slug}/` : '', wordCount: countWords(content), syncState,
    syncIssue: s.issue ? issueFor(s.issue) : syncState === 'conflict' ? issueFor('conflict') : null,
    remoteModified: onSite ? iso(updated) : null, publishedAt: status === 'publish' ? iso(updated) : null,
    createdAt: iso(updated - 86_400_000), updatedAt: iso(updated), revision: 3,
    sentRevision: syncState === 'queued' || syncState === 'error' ? 3 : undefined,
  }
}

const remoteOf = (p: MockPost, change: Partial<RemotePost> = {}): RemotePost => ({
  id: p.wpId, title: p.title, content: p.content, excerpt: p.excerpt, slug: p.slug, status: p.remoteStatus || 'draft',
  date: p.publishedAt ?? p.createdAt, modified: p.remoteModified ?? p.updatedAt, authorId: p.authorId,
  featuredMedia: 0, categories: p.categories, tags: [], format: p.format, sticky: p.sticky, link: p.link, ...change,
})

function largeStories(): seed.StorySeed[] {
  const places = ['Harbour', 'Old Town', 'Ring Road', 'North Beach', 'Station', 'Fort', 'Market', 'Lake']
  const events = ['council meeting ends in walkout', 'new school opens', 'water supply cut on Sunday', 'cricket final tonight', 'traffic changes from Monday', 'festival draws record crowds']
  const states = ['publish/synced', 'publish/synced', 'publish/synced', 'draft/local', 'draft/synced', 'pending/synced', 'future/synced', 'trash/synced']
  return Array.from({ length: 10_000 }, (_, i) => ({
    title: `${places[i % places.length]}: ${events[(i * 7) % events.length]} (${i + 1})`,
    paragraphs: [`Report number ${i + 1}.`],
    state: states[(i * 13) % states.length]!,
    author: [7, 12, 15][i % 3],
    hoursAgo: i * 1.7 + 0.1,
    categories: [1 + (i % 11)],
    language: 'en',
  }))
}

/** As the service's housekeeping: the newest 50 versions of a story, and the newest of each of the last 30 days. */
export function keepVersions(newestFirst: PostVersion[], now: number): PostVersion[] {
  const days = new Set<number>()
  return newestFirst.filter((v, i) => {
    const t = Date.parse(v.createdAt)
    const day = Math.floor(t / 86_400_000)
    const first = !days.has(day)
    days.add(day)
    return i < 50 || (first && t >= now - 30 * 86_400_000)
  })
}

export function seedDesk(profile: Profile, flags: Flag[]): Desk {
  const host = new URL(profile.siteUrl).host
  const hindi = profile.id === 'p-hindi'
  const harbour = profile.id === 'p-harbour'
  const authors = hindi ? seed.hindiAuthors : seed.harbourAuthors
  let list: seed.StorySeed[] = hindi ? seed.hindiStories : harbour ? seed.harbourStories : profile.id.startsWith('p-') && profile.id.length > 4 && !/\d/.test(profile.id) ? seed.otherStories : []
  if (harbour && flags.includes('large')) list = [...list, ...largeStories()]
  const posts = list.map((s, i) => makePost(profile.id, `${profile.id}-s${i + 1}`, s, authors, host, 100 + i))
  for (const p of posts) {
    if (p.syncState !== 'conflict') continue
    p.theirs = remoteOf(p, {
      title: `${p.title}, says transport office`,
      content: p.content.replace('5 more', '7 more').replace('</p>', ' Weekend fares stay the same.</p>'),
      modified: iso(hours(2)),
    })
    p.content = p.content.replace('Monthly passes', 'Monthly and weekly passes')
  }
  const categories = hindi ? seed.hindiCategories : seed.harbourCategories
  const tags = hindi ? seed.hindiTags : seed.harbourTags
  const images = hindi ? [seed.imageSeeds[4]!] : harbour ? seed.imageSeeds : []
  const media: Media[] = seed.imageSeeds.map((img, i) => ({
    id: `${profile.id}.m${i + 1}`, profileId: profile.id, wpId: i < 5 ? 500 + i : 0, sha256: `seed${i}`, fileName: `${img.name}.jpg`,
    mime: 'image/jpeg', width: img.width, height: img.height, size: 180_000 + i * 23_000, altText: img.alt, caption: img.caption,
    credit: img.credit, remoteUrl: i < 5 ? `https://${host}/wp-content/uploads/2026/12/${img.name}.jpg` : '',
    uploadState: i < 5 ? ('uploaded' as const) : ('local' as const), createdAt: iso(hours(10 + i * 30)),
  })).filter((m) => images.some((img) => m.fileName.startsWith(img.name)))
  const outbox: Desk['outbox'] = posts
    .filter((p) => p.syncState === 'queued' || (p.syncState === 'error' && p.syncIssue?.code !== 'remote_gone'))
    .map((p, i) => ({
      id: i + 1, profileId: profile.id, postId: p.id, action: 'save_post' as const,
      state: p.syncState === 'error' ? ('blocked' as const) : ('queued' as const), attempts: p.syncState === 'error' ? 3 : 0,
      nextAttemptAt: iso(Date.now() + 1500), lastError: p.syncIssue?.title ?? '', createdAt: iso(hours(0.1)), post: null,
    }))
  const siteMedia: SiteMedia[] = Array.from({ length: harbour ? 18 : hindi ? 6 : 0 }, (_, i) => {
    const img = seed.imageSeeds[i % seed.imageSeeds.length]!
    const url = `https://${host}/wp-content/uploads/2026/${11 - (i % 3)}/${img.name}-${i}.jpg`
    return {
      wpId: 900 + i, mediaId: harbour && i < 5 ? `${profile.id}.m${i + 1}` : '', sourceUrl: url, thumbUrl: url, slug: `${img.name}-${i}`,
      fileName: `${img.name}-${i}.jpg`, mime: 'image/jpeg', width: img.width, height: img.height, altText: img.alt,
      caption: img.caption, date: iso(hours(200 + i * 40)),
    }
  })
  const sitePosts: SitePost[] = [
    ...posts.filter((p) => p.wpId).map((p) => ({ wpId: p.wpId, postId: p.id, title: p.title, status: p.remoteStatus, date: p.createdAt, modified: p.updatedAt, link: p.link })),
    ...Array.from({ length: harbour || hindi ? 34 : 0 }, (_, i) => ({
      wpId: 2000 + i, postId: '',
      title: hindi ? `पुरानी ख़बर: ${['नगर निगम', 'गंगा', 'बिजली', 'किसान'][i % 4]} पर रिपोर्ट ${i + 1}` : `Archive: ${['ferry', 'budget', 'cricket', 'schools', 'monsoon'][i % 5]} report ${i + 1}`,
      status: 'publish', date: iso(hours(500 + i * 72)), modified: iso(hours(500 + i * 72)), link: `https://${host}/archive-${i + 1}/`,
    })),
  ]
  const terms: Term[] = [
    ...categories.map(([wpId, name, parentId]) => ({ profileId: profile.id, wpId, taxonomy: 'category' as const, name, slug: name.toLowerCase(), parentId, count: 3 + wpId * 2 })),
    ...tags.map((name, i) => ({ profileId: profile.id, wpId: 300 + i, taxonomy: 'post_tag' as const, name, slug: name.toLowerCase(), parentId: 0, count: 10 - (i % 7) })),
  ]
  return { posts, versions: {}, media, siteMedia, sitePosts, terms, outbox, change: 1, lastSyncAt: iso(hours(0.05)), next: 1, touched: [] }
}

export interface Hooks {
  /** Keeps an image for the browser to show at this address. */
  storeImage?: (url: string, body: Blob | string) => void
  /** Makes a new image file from an old one. Resolves to its size. */
  editImage?: (from: string, to: string, edit: Edit) => Promise<{ width: number; height: number } | null>
  readImage?: (body: Blob) => Promise<{ width: number; height: number; sha256: string } | null>
}
type Edit = { rotate?: number; crop?: { x: number; y: number; width: number; height: number }; maxSide?: number }

type Handler = (id: string, body: any, query: URLSearchParams, id2: string) => unknown
const SEND_MS = { normal: 2500, slow: 25_000 }

export function newsroom(
  getDesk: (profileId: string) => Desk,
  profileOf: (profileId: string) => Profile,
  flags: Flag[],
  missedSchedule: () => 'ask' | 'publish',
  hooks: Hooks,
): [string, RegExp, Handler][] {
  const findPost = (id: string): [MockPost, Desk] => {
    const profileId = id.slice(0, id.lastIndexOf('-'))
    const desk = getDesk(profileId)
    const p = desk.posts.find((x) => x.id === id)
    if (!p) throw notFound()
    return [p, desk]
  }
  const findMedia = (id: string): [Media, Desk] => {
    for (const profileId of id.includes('.') ? [id.split('.')[0]!] : []) {
      const desk = getDesk(profileId)
      const m = desk.media.find((x) => x.id === id)
      if (m) return [m, desk]
    }
    throw notFound()
  }
  const reachable = (profileId: string) => !flags.includes('offline') && !profileOf(profileId).siteUrl.includes('offline')
  const changed = (desk: Desk) => desk.change++
  const listItem = ({ content: _, theirs: _t, sentRevision: _s, ...p }: MockPost): Post => p

  const addVersion = (desk: Desk, p: MockPost, reason: PostVersion['reason'], text = p) => {
    const list = (desk.versions[p.id] ??= [])
    list.unshift({ id: desk.next++, postId: p.id, title: text.title, content: text.content, reason, createdAt: new Date().toISOString() })
    desk.versions[p.id] = keepVersions(list, Date.now())
  }

  /** Moves the pretend outbox on. Runs before every answer. */
  function tick(profileId: string) {
    const desk = getDesk(profileId)
    const now = Date.now()
    for (const e of desk.outbox) {
      const p = desk.posts.find((x) => x.id === e.postId)
      if (e.state === 'queued' && Date.parse(e.nextAttemptAt) <= now) {
        if (!reachable(profileId)) {
          e.attempts++
          e.nextAttemptAt = iso(now + 30_000)
          e.lastError = 'The site did not answer. NewsDesk will try again.'
        } else {
          e.state = 'running'
          e.startedAt = now
        }
        changed(desk)
      } else if (e.state === 'running' && now - e.startedAt! >= SEND_MS[flags.includes('slow') ? 'slow' : 'normal']) {
        desk.outbox = desk.outbox.filter((x) => x !== e)
        if (p) finishSending(desk, p, now)
        changed(desk)
      }
    }
  }

  function finishSending(desk: Desk, p: MockPost, now: number) {
    if (p.status === 'future' && p.scheduledAt && Date.parse(p.scheduledAt) < now) {
      if (missedSchedule() === 'ask') {
        Object.assign(p, { syncState: 'error', syncIssue: issueFor('missed_schedule') })
        return
      }
      p.status = 'publish'
    }
    const host = new URL(profileOf(p.profileId).siteUrl).host
    const wpId = p.wpId || 3000 + desk.next++
    const slug = p.slug || `story-${wpId}`
    // Like the sync engine: images that reached the site get their real addresses, if nobody typed meanwhile.
    if (p.status !== 'trash' && /newsdesk-media:\/\//.test(p.content) && p.revision === p.sentRevision) {
      p.content = p.content
        .replace(/newsdesk-media:\/\/([a-z0-9.-]+)/g, (_, id) => {
          const m = desk.media.find((x) => x.id === id)
          if (!m) return _
          Object.assign(m, { uploadState: 'uploaded', wpId: m.wpId || 700 + desk.next++, remoteUrl: m.remoteUrl || `https://${host}/wp-content/uploads/${m.fileName}` })
          return m.remoteUrl
        })
        .replace(/"nd:[a-z0-9.-]+"/g, () => String(700 + desk.next))
        .replace(/wp-image-nd:[a-z0-9.-]+/g, () => `wp-image-${700 + desk.next}`)
      p.revision++
      p.sentRevision = p.revision
      p.updatedAt = iso(now)
    }
    Object.assign(p, {
      wpId, slug, link: `https://${host}/${slug}/`, remoteStatus: p.status === 'trash' ? 'trash' : p.status,
      syncState: p.revision === p.sentRevision ? 'synced' : 'dirty', syncIssue: null, remoteModified: iso(now),
      publishedAt: p.status === 'publish' ? (p.publishedAt ?? iso(now)) : p.publishedAt,
    })
  }

  const queue = (desk: Desk, p: MockPost, action: OutboxEntry['action'] = 'save_post') => {
    desk.outbox = desk.outbox.filter((e) => e.postId !== p.id || e.state === 'running')
    desk.outbox.push({
      id: desk.next++, profileId: p.profileId, postId: p.id, action, state: 'queued', attempts: 0,
      nextAttemptAt: iso(Date.now() + 1000), lastError: '', createdAt: iso(Date.now()), post: null,
    })
    p.sentRevision = p.revision
    Object.assign(p, { syncState: 'queued', syncIssue: null })
  }

  /** In the stale simulation, someone else changes a story a few seconds after it is opened. */
  const elsewhere = (desk: Desk, id: string) => {
    if (!flags.includes('stale') || desk.touched.includes(id)) return
    desk.touched.push(id)
    setTimeout(() => {
      const p = desk.posts.find((x) => x.id === id)
      if (!p) return
      p.content += '\n\n<!-- wp:paragraph -->\n<p>Added in another window: the council will meet again on Friday.</p>\n<!-- /wp:paragraph -->'
      p.revision++
      p.updatedAt = new Date().toISOString()
      changed(desk)
    }, 6000)
  }

  const list = (profileId: string, _: unknown, q: URLSearchParams) => {
    const { asc, author, category, limit, offset, search: words } = R.postQuery(q)
    const desk = getDesk(profileId)
    const statuses = q.getAll('status')
    const syncs = q.getAll('sync')
    const search = words.toLowerCase()
    let items = desk.posts.filter(
      (p) =>
        (!statuses.length || statuses.includes(p.status)) &&
        (!syncs.length || syncs.includes(p.syncState)) &&
        (!author || p.authorId === author) &&
        (!category || p.categories.includes(category)) &&
        (!search || p.title.toLowerCase().includes(search) || p.content.toLowerCase().includes(search) || p.tags.some((t) => t.toLowerCase().includes(search))),
    )
    const sort = q.get('sort') ?? 'updated'
    const key = (p: MockPost) =>
      sort === 'title' ? p.title.toLowerCase() : sort === 'scheduled' ? (p.scheduledAt ?? '9') : sort === 'published' ? (p.publishedAt ?? '0') : p.updatedAt
    const dir = asc ? 1 : -1
    items = [...items].sort((a, b) => (key(a) < key(b) ? -dir : key(a) > key(b) ? dir : 0))
    return { items: items.slice(offset, offset + limit).map(listItem), total: items.length }
  }

  const counts = (profileId: string) => {
    const status: Record<string, number> = {}
    const sync: Record<string, number> = {}
    for (const p of getDesk(profileId).posts) {
      status[p.status] = (status[p.status] ?? 0) + 1
      sync[p.syncState] = (sync[p.syncState] ?? 0) + 1
    }
    return { status, sync }
  }

  const create = (profileId: string, body: Partial<MockPost>) => {
    const desk = getDesk(profileId)
    const user = profileOf(profileId).user
    const now = iso(Date.now())
    const p: MockPost = {
      id: `${profileId}-n${desk.next++}`, profileId, wpId: 0, title: '', content: '', excerpt: '', slug: '', featuredMediaId: '',
      categories: [], tags: [], format: 'standard', sticky: false, meta: {}, status: 'draft', remoteStatus: '', scheduledAt: null,
      authorId: user.id, authorName: user.displayName, link: '', wordCount: 0, syncState: 'local', syncIssue: null,
      remoteModified: null, publishedAt: null, createdAt: now, updatedAt: now, revision: 1, ...body,
    }
    p.wordCount = countWords(p.content)
    desk.posts.unshift(p)
    changed(desk)
    return p
  }

  /** The featured image must be in the story's own site library, as in the service. */
  const ownPicture = (profileId: string, fields: { featuredMediaId?: string }) => {
    const id = fields.featuredMediaId
    if (id && !getDesk(profileId).media.some((m) => m.id === id)) throw R.notOwnPicture()
  }

  const patch = (id: string, body: unknown) => {
    const { revision, reason, ...fields } = R.postPatch(body)
    const [p, desk] = findPost(id)
    ownPicture(p.profileId, fields)
    if (revision !== p.revision) throw stale()
    const differs = Object.entries(fields).some(([k, v]) => JSON.stringify(p[k as keyof MockPost]) !== JSON.stringify(v))
    const newest = desk.versions[id]?.[0]
    if (reason === 'autosave' && differs && (!newest || Date.now() - Date.parse(newest.createdAt) > 5 * 60_000)) addVersion(desk, p, 'autosave')
    // Before AI text is applied: the text as it is now, once.
    if (reason === 'before_ai' && !(newest?.reason === 'before_ai' && newest.title === p.title && newest.content === p.content)) addVersion(desk, p, 'before_ai')
    if (differs) {
      Object.assign(p, fields, { revision: p.revision + 1, updatedAt: iso(Date.now()), wordCount: countWords(fields.content ?? p.content) })
      if (p.syncState === 'synced') p.syncState = 'dirty'
      changed(desk)
    }
    if (reason === 'manual') addVersion(desk, p, 'manual')
    return p
  }

  const submit = (id: string, raw: unknown) => {
    const body = R.submitRequest(raw)
    const [p, desk] = findPost(id)
    if (body.revision !== p.revision) throw stale()
    const caps = profileOf(p.profileId).user.capabilities
    if (['publish', 'future', 'private'].includes(body.status) && !caps.publish_posts && body.status !== p.remoteStatus)
      throw new Refused(422, 'no_publish_capability', issueFor('no_publish_capability').title, issueFor('no_publish_capability'))
    addVersion(desk, p, 'before_sync')
    Object.assign(p, { status: body.status, scheduledAt: body.status === 'future' ? body.scheduledAt : p.scheduledAt })
    queue(desk, p)
    changed(desk)
    return p
  }

  const cancel = (id: string) => {
    const [p, desk] = findPost(id)
    const mine = desk.outbox.filter((e) => e.postId === id)
    if (mine.some((e) => e.state === 'running')) throw new Refused(409, 'busy', 'The story is being sent right now.')
    if (!mine.length) throw notFound()
    desk.outbox = desk.outbox.filter((e) => e.postId !== id)
    Object.assign(p, { status: p.remoteStatus || 'draft', syncState: p.wpId ? 'dirty' : 'local', syncIssue: null })
    changed(desk)
    return p
  }

  const retry = (id: string) => {
    const [p, desk] = findPost(id)
    const mine = desk.outbox.filter((e) => e.postId === id)
    if (!mine.length) queue(desk, p)
    for (const e of mine) Object.assign(e, { state: e.state === 'running' ? 'running' : 'queued', nextAttemptAt: iso(Date.now()) })
    Object.assign(p, { syncState: 'queued', syncIssue: null })
    changed(desk)
    return p
  }

  const trash = (id: string) => {
    const [p, desk] = findPost(id)
    p.status = 'trash'
    if (p.wpId && p.syncIssue?.code !== 'remote_gone') queue(desk, p, 'trash_post')
    else Object.assign(p, { syncState: p.wpId ? 'synced' : 'local', syncIssue: null })
    changed(desk)
    return p
  }

  const restore = (id: string) => {
    const [p, desk] = findPost(id)
    p.status = 'draft'
    if (p.wpId) queue(desk, p)
    changed(desk)
    return p
  }

  const remove = (id: string) => {
    const [p, desk] = findPost(id)
    if (p.status !== 'trash') throw R.removeRefusals.notTrashed()
    if (desk.outbox.some((e) => e.postId === id)) throw R.removeRefusals.stillSending()
    desk.posts = desk.posts.filter((x) => x !== p)
    changed(desk)
  }

  const conflict = (id: string) => {
    const [p] = findPost(id)
    if (p.syncState !== 'conflict' || !p.theirs) throw notFound()
    return { mine: p, theirs: p.theirs, base: remoteOf(p, { modified: p.remoteModified ?? p.updatedAt }) }
  }

  const resolve = (id: string, body: unknown) => {
    const choice = R.resolution(body)
    const [p, desk] = findPost(id)
    const theirs = p.theirs
    if (p.syncState !== 'conflict' || !theirs) throw stale()
    delete p.theirs
    let copyId: string | undefined
    if (choice === 'mine') {
      queue(desk, p)
    } else {
      addVersion(desk, p, 'conflict')
      if (choice === 'copy') copyId = create(p.profileId, { title: p.title, content: p.content, categories: p.categories, tags: p.tags }).id
      Object.assign(p, { title: theirs.title, content: theirs.content, excerpt: theirs.excerpt, revision: p.revision + 1, syncState: 'synced', syncIssue: null, updatedAt: iso(Date.now()) })
    }
    changed(desk)
    return { post: p, copyId }
  }

  const syncStatus = (profileId: string) => {
    tick(profileId)
    const desk = getDesk(profileId)
    const online = reachable(profileId)
    return {
      online,
      syncing: desk.outbox.some((e) => e.state === 'running'),
      lastSyncAt: desk.lastSyncAt,
      queued: desk.outbox.filter((e) => e.state !== 'blocked').length,
      attention: desk.posts.filter((p) => p.syncState === 'conflict' || p.syncState === 'error').length,
      issue: online ? null : issueFor('unreachable'),
      change: `${desk.change}`,
    }
  }

  const needSite = (profileId: string) => {
    if (!reachable(profileId)) throw new Refused(503, 'offline', 'The site is not reachable.')
  }

  const page = <T,>(all: T[], q: URLSearchParams, per: number, match: (x: T) => string) => {
    const { search: words, page: n } = R.siteQuery(q)
    const search = words.toLowerCase()
    const found = search ? all.filter((x) => match(x).toLowerCase().includes(search)) : all
    return { items: found.slice((n - 1) * per, n * per), total: found.length }
  }

  const importPost = (profileId: string, _: unknown, __: unknown, wpId: string) => {
    needSite(profileId)
    const desk = getDesk(profileId)
    const sp = desk.sitePosts.find((x) => x.wpId === Number(wpId))
    if (!sp) throw notFound()
    if (sp.postId) return findPost(sp.postId)[0]
    const p = create(profileId, {
      title: sp.title, wpId: sp.wpId, status: 'publish', remoteStatus: 'publish', syncState: 'synced', link: sp.link,
      content: blocks([`This story was brought from the site. It was first published on ${sp.date.slice(0, 10)}.`]),
      publishedAt: sp.date, remoteModified: sp.modified, authorName: 'Archive desk', authorId: 40,
    })
    sp.postId = p.id
    return p
  }

  const mediaList = (profileId: string, _: unknown, q: URLSearchParams) => {
    const { limit, offset } = R.pageQuery(q, 50, 'search')
    const search = R.searchText(q).toLowerCase()
    const desk = getDesk(profileId)
    const found = desk.media.filter((m) => !search || `${m.fileName} ${m.altText} ${m.caption} ${m.credit}`.toLowerCase().includes(search))
    return { items: found.slice(offset, offset + limit), total: found.length }
  }

  const fileUrl = (id: string) => `/api/media/${id}/file`

  const upload = async (profileId: string, body: Blob, q: URLSearchParams) => {
    R.params(q, 'fileName')
    const desk = getDesk(profileId)
    if (!profileOf(profileId).user.capabilities.upload_files) throw new Refused(403, 'no_upload_capability', 'This account cannot upload images.')
    if (body.size > R.MAX_UPLOAD) throw R.uploadTooLarge()
    const read = hooks.readImage ? await hooks.readImage(body) : { width: 1200, height: 800, sha256: `${body.size}-${q.get('fileName')}` }
    if (!read || !/^image\/(jpeg|png|gif|webp)$/.test(body.type || 'image/jpeg'))
      throw new Refused(415, 'invalid', 'This file is not a picture NewsDesk can use. Use JPEG, PNG, GIF or WebP.')
    const same = desk.media.find((m) => m.sha256 === read.sha256)
    if (same) return R.answer(200, same) // the picture was there: not a new one
    const id = `${profileId}.u${desk.next++}`
    const m: Media = {
      id, profileId, wpId: 0, sha256: read.sha256, fileName: q.get('fileName') ?? 'image.jpg', mime: body.type || 'image/jpeg',
      width: read.width, height: read.height, size: body.size, altText: '', caption: '', credit: '', remoteUrl: '',
      uploadState: 'local', createdAt: iso(Date.now()),
    }
    hooks.storeImage?.(fileUrl(id), body)
    desk.media.unshift(m)
    changed(desk)
    return m
  }

  const editImage = async (id: string, raw: unknown) => {
    const edit: Edit = R.mediaEdit(raw)
    const [m, desk] = findMedia(id)
    const newId = `${m.profileId}.e${desk.next++}`
    const size = (await hooks.editImage?.(fileUrl(id), fileUrl(newId), edit)) ?? null
    let { width, height } = m
    if (edit.rotate === 90 || edit.rotate === 270) [width, height] = [height, width]
    if (edit.crop) ({ width, height } = edit.crop)
    if (edit.maxSide && Math.max(width, height) > edit.maxSide) {
      const f = edit.maxSide / Math.max(width, height)
      ;[width, height] = [Math.round(width * f), Math.round(height * f)]
    }
    const copy: Media = { ...m, ...(size ?? { width, height }), id: newId, wpId: 0, remoteUrl: '', uploadState: 'local', sha256: `${m.sha256}-${newId}`, fileName: m.fileName.replace(/(\.\w+)?$/, '-edited$1'), createdAt: iso(Date.now()) }
    desk.media.unshift(copy)
    changed(desk)
    return copy
  }

  const removeMedia = (id: string) => {
    const [m, desk] = findMedia(id)
    // As the service: stories in the trash count too, and so does work waiting to be sent.
    const user = desk.posts.find((p) => p.featuredMediaId === id || p.content.includes(`newsdesk-media://${id}`))
    const sending = desk.outbox.some((e) => e.post?.featuredMediaId === id || e.post?.content?.includes(`newsdesk-media://${id}`))
    if (user || sending) throw new Refused(409, 'in_use', 'A story still uses this picture. Remove it from the story first.')
    desk.media = desk.media.filter((x) => x !== m)
    changed(desk)
  }

  const importMedia = (profileId: string, _: unknown, __: unknown, wpId: string) => {
    needSite(profileId)
    const desk = getDesk(profileId)
    const sm = desk.siteMedia.find((x) => x.wpId === Number(wpId))
    if (!sm) throw notFound()
    const have = desk.media.find((m) => m.id === sm.mediaId)
    if (have) return have
    const id = `${profileId}.s${desk.next++}`
    const m: Media = {
      id, profileId, wpId: sm.wpId, sha256: `site-${sm.wpId}`, fileName: sm.fileName, mime: sm.mime, width: sm.width, height: sm.height,
      size: 200_000, altText: sm.altText, caption: sm.caption, credit: '', remoteUrl: sm.sourceUrl, uploadState: 'uploaded', createdAt: iso(Date.now()),
    }
    const look = seed.imageSeeds.find((x) => sm.fileName.startsWith(x.name)) ?? seed.imageSeeds[0]!
    hooks.storeImage?.(fileUrl(id), seed.drawImage(look))
    sm.mediaId = id
    desk.media.unshift(m)
    changed(desk)
    return m
  }

  const P = '([^/]+)'
  return [
    ['GET', new RegExp(`^profiles/${P}/posts$`), (id, _, q) => (tick(id), list(id, _, q))],
    ['POST', new RegExp(`^profiles/${P}/posts$`), (id, b) => {
      const fields = R.postFields(b)
      profileOf(id)
      ownPicture(id, fields)
      return create(id, fields)
    }],
    ['GET', new RegExp(`^profiles/${P}/posts/counts$`), counts],
    ['GET', new RegExp(`^posts/${P}$`), (id) => {
      const [p, desk] = findPost(id)
      elsewhere(desk, id)
      return p
    }],
    ['PATCH', new RegExp(`^posts/${P}$`), patch],
    ['DELETE', new RegExp(`^posts/${P}$`), remove],
    ['POST', new RegExp(`^posts/${P}/submit$`), submit],
    ['POST', new RegExp(`^posts/${P}/cancel$`), cancel],
    ['POST', new RegExp(`^posts/${P}/retry$`), retry],
    ['POST', new RegExp(`^posts/${P}/trash$`), trash],
    ['POST', new RegExp(`^posts/${P}/restore$`), restore],
    ['POST', new RegExp(`^posts/${P}/duplicate$`), (id) => {
      const [p] = findPost(id)
      return create(p.profileId, { title: p.title, content: p.content, excerpt: p.excerpt, categories: p.categories, tags: p.tags, featuredMediaId: p.featuredMediaId, meta: p.meta })
    }],
    ['GET', new RegExp(`^posts/${P}/conflict$`), conflict],
    ['POST', new RegExp(`^posts/${P}/conflict$`), resolve],
    ['GET', new RegExp(`^posts/${P}/versions$`), (id, _, q) => {
      const { limit, offset } = R.pageQuery(q, 100)
      const all = findPost(id)[1].versions[id] ?? []
      return { items: all.slice(offset, offset + limit).map(({ content: _c, ...v }) => v), total: all.length }
    }],
    ['GET', new RegExp(`^posts/${P}/versions/(\\d+)$`), (id, _, __, v) => {
      const found = findPost(id)[1].versions[id]?.find((x) => x.id === Number(v))
      if (!found) throw notFound()
      return found
    }],
    ['GET', new RegExp(`^profiles/${P}/terms$`), (id, _, q) => {
      const taxonomy = R.taxonomy(q)
      return { items: getDesk(id).terms.filter((t) => t.taxonomy === taxonomy) }
    }],
    ['GET', new RegExp(`^profiles/${P}/sync$`), syncStatus],
    ['POST', new RegExp(`^profiles/${P}/sync$`), (id) => {
      const desk = getDesk(id)
      if (reachable(id)) desk.lastSyncAt = iso(Date.now())
      for (const e of desk.outbox) if (e.state === 'queued') e.nextAttemptAt = iso(Date.now())
      changed(desk)
    }],
    ['GET', new RegExp(`^profiles/${P}/outbox$`), (id) => {
      tick(id)
      const desk = getDesk(id)
      return { items: desk.outbox.map(({ startedAt: _, ...e }) => ({ ...e, post: desk.posts.find((p) => p.id === e.postId) ? listItem(desk.posts.find((p) => p.id === e.postId)!) : null })) }
    }],
    ['GET', new RegExp(`^profiles/${P}/site-posts$`), (id, _, q) => (needSite(id), page(getDesk(id).sitePosts, q, 20, (x) => x.title))],
    ['POST', new RegExp(`^profiles/${P}/site-posts/(\\d+)/import$`), importPost],
    ['GET', new RegExp(`^profiles/${P}/media$`), mediaList],
    ['POST', new RegExp(`^profiles/${P}/media$`), upload],
    ['GET', new RegExp(`^media/${P}$`), (id) => findMedia(id)[0]],
    ['PATCH', new RegExp(`^media/${P}$`), (id, b) => {
      const change = R.mediaPatch(b)
      const [m, desk] = findMedia(id)
      if (change.fileName !== undefined) {
        if (m.wpId || m.uploadState === 'queued' || m.uploadState === 'uploaded') throw R.fileNameFixed()
        change.fileName = R.baseName(change.fileName) + (m.fileName.match(/\.\w+$/)?.[0] ?? '')
      }
      Object.assign(m, change)
      changed(desk)
      return m
    }],
    ['DELETE', new RegExp(`^media/${P}$`), removeMedia],
    ['POST', new RegExp(`^media/${P}/edit$`), async (id, b) => R.answer(201, await editImage(id, b))],
    ['GET', new RegExp(`^profiles/${P}/site-media$`), (id, _, q) => (needSite(id), page(getDesk(id).siteMedia, q, 40, (x) => `${x.fileName} ${x.altText}`))],
    ['POST', new RegExp(`^profiles/${P}/site-media/(\\d+)/import$`), importMedia],
  ]
}
