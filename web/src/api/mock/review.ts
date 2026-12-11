import type { Post, PostStatus, RemoteRevision, ReviewDecision, ReviewNote } from '../types'
import type { MockContext, MockRoute } from './m3'
import { Refused, type Desk } from './newsroom'

// Review in the pretend service: stories waiting from several writers, notes that travel with the
// NewsDesk plugin (on the Harbour Post and the Hindi site), and the site's earlier versions.

type MockPost = Desk['posts'][number]
type ReviewDesk = Desk & { reviewNotes?: Record<string, ReviewNote[]>; reviewSeeded?: boolean }

const iso = (ms: number) => new Date(ms).toISOString()
const hoursAgo = (h: number) => iso(Date.now() - h * 3_600_000)
const blocks = (paragraphs: string[]) => paragraphs.map((p) => `<!-- wp:paragraph -->\n<p>${p}</p>\n<!-- /wp:paragraph -->`).join('\n\n')
const countWords = (html: string) => html.replace(/<[^>]+>/g, ' ').split(/\s+/).filter((w) => /[\p{L}\p{N}]/u.test(w)).length
const P = '([^/]+)'

interface Waiting {
  key: string
  title: string
  paragraphs: string[]
  author: number
  authorName: string
  hours: number
  language: 'en' | 'hi' | 'hinglish'
  /** Earlier versions on the site, newest first: who, how long ago, and the text then. */
  before?: { author: number; hours: number; paragraphs: string[] }[]
  notes?: { author: number; name: string; kind: ReviewNote['kind']; hours: number; body: string; local?: boolean }[]
}

const harbourWaiting: Waiting[] = [
  {
    key: 'r1',
    title: 'Metro ka naya route: Ring Road par 6 naye station, kaam March se',
    paragraphs: [
      'Metro rail corporation ne Ring Road line ka naya naksha jaari kar diya hai. Isme 6 naye station honge, jinme Market aur Station Road bhi shamil hain.',
      'Kaam March se shuru hoga aur pehla hissa 2028 tak khulne ki ummeed hai. Corporation ke mutabik roz 80,000 log is line par safar karenge.',
    ],
    author: 12, authorName: 'Rahul Verma', hours: 26, language: 'hinglish',
    before: [{ author: 12, hours: 27, paragraphs: ['Metro rail corporation ne Ring Road line ka naya naksha jaari kiya.', 'Kaam March se shuru hoga.'] }],
    notes: [{ author: 12, name: 'Rahul Verma', kind: 'note', hours: 26, body: 'Photo shaam tak bhejta hoon, caption ready hai.' }],
  },
  {
    key: 'r2',
    title: 'बंदरगाह पर दो नई क्रेन लगीं, जहाज़ों का इंतज़ार घटेगा',
    paragraphs: [
      'बंदरगाह पर बुधवार को दो नई क्रेन ने काम शुरू कर दिया। पोर्ट ट्रस्ट का कहना है कि इससे जहाज़ों को माल उतारने के लिए अब दो दिन की जगह एक दिन रुकना होगा।',
      'हर क्रेन एक घंटे में 30 कंटेनर उतार सकती है।',
    ],
    author: 15, authorName: 'Priya Nair', hours: 9, language: 'hi',
  },
  {
    key: 'r3',
    title: 'Night buses return to the old town from Monday',
    paragraphs: [
      'Night buses will run through the old town again from Monday, three years after the service was cut.',
      'Route N4 leaves the station every 30 minutes from 11 pm to 5 am, stopping at the fort, the market and North Beach.',
      '“People who work late asked for this again and again,” said transport officer Kavita Rao.',
    ],
    author: 15, authorName: 'Priya Nair', hours: 2, language: 'en',
    before: [
      {
        author: 7, hours: 20,
        paragraphs: ['Night buses will run through the old town again from Monday, three years after the service was cut.', 'The council says the buses will run all night.'],
      },
      {
        author: 15, hours: 22,
        paragraphs: ['Night buses will run in the old town again from Monday.', 'The council says the buses will run all night.'],
      },
    ],
    notes: [
      { author: 7, name: 'Asha Menon', kind: 'returned', hours: 20, body: 'Please add the timetable and a quote from the transport office.' },
      { author: 15, name: 'Priya Nair', kind: 'note', hours: 2, body: 'Added both. The timetable is in the second paragraph.' },
    ],
  },
]

/** Notes on the Hindi site's own seeded stories, by their number in the seed. */
const hindiNotes: Record<string, NonNullable<Waiting['notes']>> = {
  s1: [{ author: 21, name: 'सुनीता यादव', kind: 'approved', hours: 2, body: 'बढ़िया रिपोर्ट। शीर्षक थोड़ा छोटा किया है।' }],
  s7: [{ author: 21, name: 'सुनीता यादव', kind: 'returned', hours: 19, body: 'Date sheet ki PDF ka link aur board ka official bayan jodiye, phir dobara bhejiye.' }],
}

const companionSites = ['p-harbour', 'p-hindi']

/** Mock routes of package J. */
export function reviewRoutes(ctx: MockContext): MockRoute[] {
  const deskOf = (postId: string) => ctx.desk(postId.slice(0, postId.lastIndexOf('-'))) as ReviewDesk
  const findPost = (postId: string): [MockPost, ReviewDesk] => {
    const desk = deskOf(postId)
    const p = desk.posts.find((x) => x.id === postId)
    if (!p) throw new Refused(404, 'not_found', 'That item no longer exists.')
    return [p, desk]
  }
  const notesOf = (desk: ReviewDesk, postId: string) => ((desk.reviewNotes ??= {})[postId] ??= [])
  const companion = (profileId: string) => ctx.profile(profileId).hasCompanion

  const note = (desk: ReviewDesk, postId: string, n: Omit<ReviewNote, 'id' | 'postId'>) => {
    const made = { ...n, id: desk.next++, postId }
    notesOf(desk, postId).push(made)
    return made
  }

  function seed(profileId: string) {
    let desk: ReviewDesk
    try {
      desk = ctx.desk(profileId) as ReviewDesk
    } catch {
      return
    }
    if (desk.reviewSeeded) return
    desk.reviewSeeded = true
    ctx.profile(profileId).hasCompanion = true
    if (profileId === 'p-hindi') {
      for (const [key, list] of Object.entries(hindiNotes))
        for (const n of list) note(desk, `p-hindi-${key}`, { remoteId: 900 + desk.next, authorId: n.author, authorName: n.name, kind: n.kind, body: n.body, createdAt: hoursAgo(n.hours) })
      return
    }
    const host = new URL(ctx.profile(profileId).siteUrl).host
    for (const [i, w] of harbourWaiting.entries()) {
      const id = `${profileId}-${w.key}`
      const content = blocks(w.paragraphs)
      const slug = `waiting-${i + 1}`
      desk.posts.push({
        id, profileId, wpId: 400 + i, title: w.title, content, excerpt: '', slug, featuredMediaId: '', categories: [3], tags: [],
        format: 'standard', sticky: false, meta: { language: w.language }, status: 'pending', remoteStatus: 'pending', scheduledAt: null,
        authorId: w.author, authorName: w.authorName, link: `https://${host}/?p=${400 + i}`, wordCount: countWords(content),
        syncState: 'synced', syncIssue: null, remoteModified: hoursAgo(w.hours), publishedAt: null,
        createdAt: hoursAgo(w.hours + 30), updatedAt: hoursAgo(w.hours), revision: 2,
      })
      for (const n of w.notes ?? [])
        note(desk, id, { remoteId: n.local ? 0 : 900 + desk.next, authorId: n.author, authorName: n.name, kind: n.kind, body: n.body, createdAt: hoursAgo(n.hours) })
    }
  }
  for (const id of companionSites) seed(id)

  function revisions(postId: string): RemoteRevision[] {
    const [p] = findPost(postId)
    if (!p.wpId) throw new Refused(422, 'not_on_site_yet', 'This story is not on the site yet.', {
      code: 'not_on_site_yet', severity: 'warning', title: 'This story is not on the site yet', detail: 'The site keeps earlier versions only once a story is there.', fix: 'Send it first.',
    })
    if (!ctx.reachable(p.profileId)) throw new Refused(503, 'offline', 'The site is not reachable.')
    const latest: RemoteRevision = { id: p.wpId * 10 + 9, authorId: p.authorId, date: p.remoteModified ?? p.updatedAt, title: p.title, content: p.content, excerpt: '' }
    const waiting = harbourWaiting.find((w) => p.id === `${p.profileId}-${w.key}`)
    const earlier = (waiting?.before ?? [{ author: p.authorId, hours: 30, paragraphs: [p.content.replace(/<[^>]+>/g, ' ').split('.')[0] + '.'] }]).map(
      (b, i): RemoteRevision => ({ id: p.wpId * 10 + 8 - i, authorId: b.author, date: hoursAgo(b.hours), title: p.title, content: blocks(b.paragraphs), excerpt: '' }),
    )
    return [latest, ...earlier]
  }

  function decide(postId: string, d: ReviewDecision) {
    const [p, desk] = findPost(postId)
    const user = ctx.profile(p.profileId).user
    const refuse = (title: string, fix: string) => {
      throw new Refused(422, 'not_pending', title, { code: 'not_pending', severity: 'error', title, detail: '', fix })
    }
    if (!user.capabilities.publish_posts || !user.capabilities.edit_others_posts) refuse('Your account may not approve stories', 'Ask an editor.')
    if (p.status !== 'pending' || p.remoteStatus !== 'pending') refuse('This story is no longer waiting for review', 'Open it to see where it is now.')
    if (d.revision !== p.revision) throw new Refused(409, 'stale', 'This story was changed somewhere else.')
    if (!d.approve && !d.note.trim()) throw new Refused(400, 'invalid', 'Say what should change.')
    const status: PostStatus = d.approve ? (d.status ?? 'publish') : 'draft'
    Object.assign(p, { status, scheduledAt: status === 'future' ? d.scheduledAt : p.scheduledAt, syncState: 'queued', syncIssue: null, sentRevision: p.revision })
    desk.outbox = desk.outbox.filter((e) => e.postId !== p.id || e.state === 'running')
    desk.outbox.push({
      id: desk.next++, profileId: p.profileId, postId: p.id, action: 'save_post', state: 'queued', attempts: 0,
      nextAttemptAt: iso(Date.now() + 1000), lastError: '', createdAt: iso(Date.now()), post: null,
    })
    if (d.note.trim()) addNote(postId, d.note, d.approve ? 'approved' : 'returned')
    desk.change++
    const { content: _c, theirs: _t, sentRevision: _s, ...post } = p
    return post satisfies Post
  }

  function addNote(postId: string, body: string, kind: ReviewNote['kind'] = 'note') {
    const [p, desk] = findPost(postId)
    if (!body.trim()) throw new Refused(400, 'invalid', 'Write the note first.')
    if (body.length > 2000) throw new Refused(400, 'invalid', 'A note can be up to 2,000 characters.')
    const { user } = ctx.profile(p.profileId)
    const sent = p.wpId > 0 && companion(p.profileId) && ctx.reachable(p.profileId)
    return note(desk, postId, { remoteId: sent ? 900 + desk.next : 0, authorId: user.id, authorName: user.displayName, kind, body: body.trim(), createdAt: iso(Date.now()) })
  }

  return [
    ['GET', new RegExp(`^posts/${P}/notes$`), (id) => [...notesOf(findPost(id)[1], id)]],
    ['POST', new RegExp(`^posts/${P}/notes$`), (id, b) => addNote(id, String(b.body ?? ''))],
    ['GET', new RegExp(`^posts/${P}/revisions$`), (id) => revisions(id)],
    ['POST', new RegExp(`^posts/${P}/review$`), (id, b) => decide(id, b)],
  ]
}
