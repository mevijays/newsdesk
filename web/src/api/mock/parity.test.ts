import { describe, expect, it } from 'vitest'
import * as R from './rules'
import { keepVersions } from './newsroom'
import { createMockFetch } from './server'
import type { PostVersion } from '../types'

// The pretend service against the service's rules: limits, required fields, allowed values, size caps,
// status and error codes. Each row names the Go handler in internal/api it copies. The rows run in
// order on one pretend service (the "several" scenario), so a row may rely on the ones before it.

type Row = {
  /** "METHOD path?query", the path after /api/. */
  call: string
  body?: unknown
  status: number
  code?: string
  /** The start of the service's message. */
  message?: string
  go: string
}

const long = (n: number, c = 'a') => c.repeat(n)
const tooLong = 'क'.repeat(1001) // counted in letters, as the service does, not bytes

const rows: Row[] = [
  // Story lists: posts.go listPosts.
  { call: 'GET profiles/p-harbour/posts?limit=200', status: 200, go: 'listPosts' },
  { call: 'GET profiles/p-harbour/posts?limit=201', status: 400, code: 'invalid', message: 'The parameter "limit" must be a whole number from 1 to 200.', go: 'listPosts' },
  { call: 'GET profiles/p-harbour/posts?limit=0', status: 400, code: 'invalid', go: 'listPosts' },
  { call: 'GET profiles/p-harbour/posts?offset=-1', status: 400, code: 'invalid', go: 'listPosts' },
  { call: 'GET profiles/p-harbour/posts?status=draft&status=publish', status: 200, go: 'listPosts' },
  { call: 'GET profiles/p-harbour/posts?status=deleted', status: 400, message: 'The status must be one of', go: 'listPosts' },
  { call: 'GET profiles/p-harbour/posts?sync=sending', status: 400, message: 'The sync state must be one of', go: 'listPosts' },
  { call: 'GET profiles/p-harbour/posts?sort=words', status: 400, message: 'Sort must be updated, title, scheduled or published.', go: 'listPosts' },
  { call: 'GET profiles/p-harbour/posts?asc=2', status: 400, go: 'listPosts' },
  { call: 'GET profiles/p-harbour/posts?author=abc', status: 400, go: 'listPosts' },
  { call: 'GET profiles/p-harbour/posts?page=2', status: 400, message: 'Unknown parameter "page".', go: 'query' },
  { call: 'GET profiles/p-harbour/posts?limit=5&limit=6', status: 400, message: 'The parameter "limit" may be given only once.', go: 'query' },
  { call: `GET profiles/p-harbour/posts?search=${long(201)}`, status: 400, message: 'The search can have at most 200 characters.', go: 'search' },
  { call: 'GET profiles/nobody/posts', status: 404, code: 'not_found', go: 'profile' },

  // New stories: posts.go createPost and postFields.check.
  { call: 'POST profiles/p-harbour/posts', body: { title: 'नई ख़बर', tags: [' a  b ', 'A B', ''] }, status: 201, go: 'createPost' },
  { call: 'POST profiles/p-harbour/posts', body: { title: tooLong }, status: 400, message: 'The headline can have at most 1000 characters.', go: 'postFields.check' },
  { call: 'POST profiles/p-harbour/posts', body: { excerpt: long(10001) }, status: 400, message: 'The summary can have at most 10000 characters.', go: 'postFields.check' },
  { call: 'POST profiles/p-harbour/posts', body: { slug: 'two words' }, status: 400, message: 'The web address name cannot contain spaces', go: 'postFields.check' },
  { call: 'POST profiles/p-harbour/posts', body: { slug: long(201) }, status: 400, message: 'The web address name can have at most 200 characters.', go: 'postFields.check' },
  { call: 'POST profiles/p-harbour/posts', body: { categories: [0] }, status: 400, message: 'A category is not valid.', go: 'postFields.check' },
  { call: 'POST profiles/p-harbour/posts', body: { categories: Array.from({ length: 101 }, (_, i) => i + 1) }, status: 400, message: 'A story can have at most 100 categories.', go: 'postFields.check' },
  { call: 'POST profiles/p-harbour/posts', body: { tags: Array.from({ length: 101 }, (_, i) => `t${i}`) }, status: 400, message: 'A story can have at most 100 tags.', go: 'postFields.check' },
  { call: 'POST profiles/p-harbour/posts', body: { tags: [long(201)] }, status: 400, message: 'A tag can have at most 200 characters.', go: 'postFields.check' },
  { call: 'POST profiles/p-harbour/posts', body: { format: 'poem' }, status: 400, message: 'The format must be one of', go: 'postFields.check' },
  { call: 'POST profiles/p-harbour/posts', body: { meta: [1] }, status: 400, message: 'The extra fields must be a JSON object of at most 64 KB.', go: 'postFields.check' },
  { call: 'POST profiles/p-harbour/posts', body: { meta: { x: long(70_000) } }, status: 400, message: 'The extra fields must be a JSON object', go: 'postFields.check' },
  { call: 'POST profiles/p-harbour/posts', body: { featuredMediaId: 'p-hindi.m5' }, status: 400, message: "The featured image is not in this site's picture library.", go: 'createPost' },
  { call: 'POST profiles/p-harbour/posts', body: { status: 'publish' }, status: 400, message: 'The request is not valid.', go: 'readJSON' },
  { call: 'POST profiles/p-harbour/posts', body: { title: 5 }, status: 400, message: 'The request is not valid.', go: 'readJSON' },
  { call: 'POST profiles/p-harbour/posts', body: [], status: 400, message: 'The request must be a JSON object.', go: 'readJSON' },

  // Saving: posts.go patchPost.
  { call: 'PATCH posts/p-harbour-s2', body: { title: 'x' }, status: 400, message: 'The revision is missing.', go: 'patchPost' },
  { call: 'PATCH posts/p-harbour-s2', body: { title: 'x', revision: 3, reason: 'typing' }, status: 400, message: 'The reason must be autosave, manual or before_ai.', go: 'patchPost' },
  { call: 'PATCH posts/p-harbour-s2', body: { featuredMediaId: 'p-harbour.m99', revision: 3 }, status: 400, message: "The featured image is not in this site's picture library.", go: 'patchPost' },
  { call: 'PATCH posts/p-harbour-s2', body: { title: 'x', revision: 2 }, status: 409, code: 'stale', go: 'patchPost' },
  { call: 'PATCH posts/p-harbour-s2', body: { title: 'Saved', revision: 3, reason: 'manual' }, status: 200, go: 'patchPost' },

  // Sending: sync.go submitPost and resolveConflict.
  { call: 'POST posts/p-harbour-s2/submit', body: { status: 'publish' }, status: 400, message: 'The revision is missing.', go: 'submitPost' },
  { call: 'POST posts/p-harbour-s2/submit', body: { revision: 4, status: 'trash' }, status: 400, message: 'The status must be draft, pending, future, publish or private.', go: 'submitPost' },
  { call: 'POST posts/p-harbour-s2/submit', body: { revision: 4, status: 'future' }, status: 400, message: 'Choose when the story should appear.', go: 'submitPost' },
  { call: 'POST posts/p-harbour-s2/submit', body: { revision: 4, status: 'publish', scheduledAt: '2030-01-01T10:00:00Z' }, status: 400, message: 'Only a scheduled story has a time.', go: 'submitPost' },
  { call: 'POST posts/p-harbour-s2/submit', body: { revision: 4, status: 'future', scheduledAt: '1999-01-01T10:00:00Z' }, status: 400, message: 'The time is not valid.', go: 'submitPost' },
  { call: 'POST posts/p-harbour-s2/submit', body: { revision: 4, status: 'future', scheduledAt: 'tomorrow' }, status: 400, message: 'The request is not valid.', go: 'readJSON' },
  { call: 'POST posts/p-harbour-s7/conflict', body: { choice: 'both' }, status: 400, message: 'The choice must be mine, theirs or copy.', go: 'resolveConflict' },

  // Removing for good: posts.go deletePost.
  { call: 'DELETE posts/p-harbour-s2', status: 409, code: 'stale', message: 'Only a story in the trash can be removed for good.', go: 'deletePost' },
  { call: 'POST posts/p-harbour-s1/trash', status: 200, go: 'trashPost' },
  { call: 'DELETE posts/p-harbour-s1', status: 409, code: 'stale', message: 'This story is still on its way to the site.', go: 'deletePost' },
  { call: 'DELETE posts/p-harbour-s14', status: 204, go: 'deletePost' },

  // History: posts.go listVersions.
  { call: 'GET posts/p-harbour-s2/versions', status: 200, go: 'listVersions' },
  { call: 'GET posts/p-harbour-s2/versions?limit=201', status: 400, go: 'listVersions' },
  { call: 'GET posts/p-harbour-s2/versions?offset=x', status: 400, go: 'listVersions' },
  { call: 'GET posts/p-harbour-s2/versions?page=1', status: 400, message: 'Unknown parameter "page".', go: 'listVersions' },

  // Terms and site searches: posts.go listTerms, sync.go siteSearch.
  { call: 'GET profiles/p-harbour/terms?taxonomy=category', status: 200, go: 'listTerms' },
  { call: 'GET profiles/p-harbour/terms', status: 400, message: 'The taxonomy must be category or post_tag.', go: 'listTerms' },
  { call: 'GET profiles/p-harbour/terms?taxonomy=tag', status: 400, go: 'listTerms' },
  { call: 'GET profiles/p-harbour/site-posts?page=0', status: 400, message: 'The parameter "page" must be a whole number from 1 to 10000.', go: 'siteSearch' },
  { call: 'GET profiles/p-harbour/site-posts?page=2&search=report', status: 200, go: 'siteSearch' },
  { call: 'GET profiles/p-harbour/site-media?limit=5', status: 400, message: 'Unknown parameter "limit".', go: 'siteSearch' },

  // Pictures: media.go.
  { call: 'GET profiles/p-harbour/media?limit=300', status: 400, go: 'listMedia' },
  { call: 'GET profiles/p-harbour/media?search=harbour&limit=10&offset=0', status: 200, go: 'listMedia' },
  { call: 'GET profiles/p-harbour/media?page=1', status: 400, message: 'Unknown parameter "page".', go: 'listMedia' },
  { call: 'POST profiles/p-harbour/media?fileName=a.png', body: new Blob(['one'], { type: 'image/png' }), status: 201, go: 'addMedia' },
  { call: 'POST profiles/p-harbour/media?fileName=a.png', body: new Blob(['one'], { type: 'image/png' }), status: 200, go: 'addMedia: the same picture again' },
  { call: 'POST profiles/p-harbour/media?name=a.png', body: new Blob(['two'], { type: 'image/png' }), status: 400, go: 'addMedia' },
  { call: 'PATCH media/p-harbour.m1', body: { altText: long(2001) }, status: 400, message: 'The description is too long.', go: 'patchMedia' },
  { call: 'PATCH media/p-harbour.m1', body: { caption: long(5001) }, status: 400, message: 'The caption is too long.', go: 'patchMedia' },
  { call: 'PATCH media/p-harbour.m1', body: { credit: long(501) }, status: 400, message: 'The credit is too long.', go: 'patchMedia' },
  { call: 'PATCH media/p-harbour.m1', body: { fileName: ' / ' }, status: 400, message: 'Enter a file name.', go: 'patchMedia' },
  { call: 'PATCH media/p-harbour.m1', body: { fileName: 'new' }, status: 409, code: 'stale', message: 'The file name cannot change once the picture is on its way to the site.', go: 'patchMedia' },
  { call: 'PATCH media/p-harbour.m1', body: { width: 5 }, status: 400, message: 'The request is not valid.', go: 'readJSON' },
  { call: 'PATCH media/p-harbour.m1', body: { altText: '  Ferry at dawn  ' }, status: 200, go: 'patchMedia' },
  { call: 'POST media/p-harbour.m1/edit', body: {}, status: 400, message: 'Choose how to change the picture.', go: 'editMedia' },
  { call: 'POST media/p-harbour.m1/edit', body: { rotate: 45 }, status: 400, message: 'Turn by 0, 90, 180 or 270 degrees.', go: 'editMedia' },
  { call: 'POST media/p-harbour.m1/edit', body: { crop: { x: 0, y: 0, width: 10 } }, status: 400, message: 'A crop needs x, y, width and height.', go: 'editMedia' },
  { call: 'POST media/p-harbour.m1/edit', body: { crop: { x: -1, y: 0, width: 10, height: 10 } }, status: 400, message: 'The crop must lie inside the picture.', go: 'editMedia' },
  { call: 'POST media/p-harbour.m1/edit', body: { maxSide: 3000 }, status: 400, message: 'The longest side must be from 16 to 2560 pixels.', go: 'editMedia' },
  { call: 'POST media/p-harbour.m1/edit', body: { rotate: 90 }, status: 201, go: 'editMedia' },
  // A story in the trash still holds its picture.
  { call: 'POST profiles/p-harbour/posts', body: { title: 'Trashed', featuredMediaId: 'p-harbour.m6' }, status: 201, go: 'createPost' },
  { call: 'DELETE media/p-harbour.m6', status: 409, code: 'in_use', message: 'A story still uses this picture.', go: 'deleteMedia (store.DeleteMedia)' },

  // Review: review.go.
  { call: 'POST posts/p-harbour-s3/review', body: { approve: false, note: 'x' }, status: 400, message: 'The revision is missing.', go: 'reviewPost' },
  { call: 'POST posts/p-harbour-s3/review', body: { revision: 3, approve: false, note: '  ' }, status: 400, message: 'Write a note for the writer before returning the story.', go: 'reviewPost' },
  { call: 'POST posts/p-harbour-s3/review', body: { revision: 3, approve: false, note: 'x', status: 'draft' }, status: 400, message: 'A returned story goes back as a draft', go: 'reviewPost' },
  { call: 'POST posts/p-harbour-s3/review', body: { revision: 3, approve: true }, status: 400, message: 'An approved story is published or scheduled.', go: 'reviewPost' },
  { call: 'POST posts/p-harbour-s3/review', body: { revision: 3, approve: true, status: 'future' }, status: 400, message: 'Choose when the story should appear.', go: 'reviewPost' },
  { call: 'POST posts/p-harbour-s3/review', body: { revision: 3, approve: true, note: long(2001) }, status: 400, message: 'The note is too long.', go: 'reviewPost' },
  { call: 'POST posts/p-harbour-s3/notes', body: { body: ' ' }, status: 400, message: 'The note is empty.', go: 'addNote' },
  { call: 'POST posts/p-harbour-s3/notes', body: { body: 'न'.repeat(2001) }, status: 400, message: 'The note is too long. It can have up to 2,000 characters.', go: 'addNote' },
  { call: 'POST posts/p-harbour-s3/notes', body: { body: 'न'.repeat(2000) }, status: 201, go: 'addNote' },
  { call: 'POST posts/p-harbour-s3/notes', body: { text: 'x' }, status: 400, message: 'The request is not valid.', go: 'readJSON' },

  // Site health: health.go.
  { call: 'GET profiles/p-harbour/stats?days=14', status: 400, message: 'Choose 7, 30 or 90 days.', go: 'siteStats' },
  { call: 'GET profiles/p-harbour/stats?days=7', status: 200, go: 'siteStats' },

  // AI: ai.go.
  { call: 'GET ai/usage?days=0', status: 400, message: 'Days must be between 1 and 3650.', go: 'aiUsage' },
  { call: 'GET ai/usage?days=3650', status: 200, go: 'aiUsage' },
  { call: 'POST ai/test', body: { baseUrl: '', model: '' }, status: 400, message: 'Enter the AI address.', go: 'aiTest' },
  { call: 'POST ai/test', body: { baseUrl: 'http://ai.example.com/v1' }, status: 400, message: 'The AI address must start with https://.', go: 'cleanAIBaseURL' },
  { call: 'POST ai/test', body: { baseUrl: 'https://u:p@ai.example.com/v1' }, status: 400, message: 'The AI address must not contain a user name or password.', go: 'cleanAIBaseURL' },
  { call: 'POST ai/test', body: { baseUrl: 'https://ai.example.com/v1?x=1' }, status: 400, message: 'The AI address must not contain ? or #.', go: 'cleanAIBaseURL' },
  { call: 'POST ai/test', body: { baseUrl: 'http://localhost:11435/v1', model: long(201) }, status: 400, message: 'The model name or key is too long.', go: 'aiTest' },
  { call: 'POST ai/review', body: { language: 'fr', title: '', paragraphs: [] }, status: 400, message: 'The language must be auto, en, hi or hinglish.', go: 'aiReview' },
  { call: 'POST ai/review', body: { language: 'en', title: '', paragraphs: [{ key: 'title', text: 'x' }] }, status: 400, message: 'Each paragraph needs its own key.', go: 'aiReview' },
  { call: 'POST ai/review', body: { language: 'en', title: '', paragraphs: [{ key: 'a', text: 'x' }, { key: 'a', text: 'y' }] }, status: 400, message: 'Each paragraph needs its own key.', go: 'aiReview' },
  { call: 'POST ai/rewrite', body: { mode: 'funnier', language: 'en', text: 'x' }, status: 400, message: 'The rewrite mode is not known.', go: 'aiRewrite' },
  { call: 'POST ai/rewrite', body: { mode: 'shorter', language: 'en', text: '  ' }, status: 400, message: 'There is no text to rewrite.', go: 'aiRewrite' },
  { call: 'PUT settings/ai-key', body: { key: ' ' }, status: 400, message: 'Enter the key.', go: 'setAIKey' },
  { call: 'PUT settings/ai-key', body: { key: 'a\nb' }, status: 400, message: 'This does not look like an AI key.', go: 'setAIKey' },
  { call: 'PUT settings/ai-key', body: { key: 'sk-1' }, status: 400, message: 'Save the AI address first, then the key.', go: 'setAIKey' },
  { call: 'PATCH settings', body: { aiBaseUrl: 'http://localhost:11435/v1' }, status: 200, go: 'patchSettings' },
  { call: 'PUT settings/ai-key', body: { key: 'sk-1' }, status: 204, go: 'setAIKey' },

  // Updates: updates.go. Check now is refused while turned off, before the once-a-minute limit.
  { call: 'GET updates', status: 200, go: 'getUpdates' },
  { call: 'POST updates/dismiss', body: { version: 'latest' }, status: 400, code: 'invalid', message: 'The version is not valid.', go: 'dismissUpdate' },
  { call: 'POST updates/dismiss', body: { version: '1.3.0-rc.1' }, status: 400, message: 'The version is not valid.', go: 'dismissUpdate' },
  { call: 'POST updates/dismiss', body: { version: '1.3.0.1' }, status: 400, message: 'The version is not valid.', go: 'dismissUpdate' },
  { call: 'POST updates/dismiss', body: {}, status: 400, message: 'The version is not valid.', go: 'dismissUpdate' },
  { call: 'POST updates/dismiss', body: { version: 1 }, status: 400, message: 'The request is not valid.', go: 'readJSON' },
  { call: 'POST updates/dismiss', body: { version: '1.3.0', why: 'x' }, status: 400, message: 'The request is not valid.', go: 'readJSON' },
  { call: 'POST updates/dismiss', body: { version: 'v1.3' }, status: 200, go: 'dismissUpdate' },
  { call: 'POST updates/check', status: 200, go: 'checkUpdates' },
  { call: 'POST updates/check', status: 429, code: 'too_soon', message: 'NewsDesk checked a moment ago.', go: 'checkUpdates' },
  { call: 'PATCH settings', body: { checkUpdates: 'yes' }, status: 400, message: 'The request is not valid.', go: 'readJSON' },
  { call: 'PATCH settings', body: { checkUpdates: false }, status: 200, go: 'patchSettings' },
  { call: 'POST updates/check', status: 409, code: 'updates_off', message: 'Checking for new versions is turned off.', go: 'checkUpdates' },
  { call: 'PATCH settings', body: { checkUpdates: true }, status: 200, go: 'patchSettings' },
]

describe('the pretend service keeps the service rules', () => {
  const mock = createMockFetch({ scenario: 'several', latency: 0 })
  for (const row of rows) {
    it(`${row.call} ${row.body === undefined ? '' : JSON.stringify(row.body).slice(0, 60)} → ${row.status} (${row.go})`, async () => {
      const [method, path] = row.call.split(' ') as [string, string]
      const blob = row.body instanceof Blob
      const init: RequestInit = { method, headers: { 'X-NewsDesk': '1', 'Content-Type': blob ? 'image/png' : 'application/json' } }
      if (row.body !== undefined) init.body = blob ? (row.body as Blob) : JSON.stringify(row.body)
      const res = await mock(`/api/${path}`, init)
      const answer = res.status >= 400 ? await res.json() : null
      expect({ status: res.status, error: answer?.error?.message }).toMatchObject({ status: row.status })
      if (row.code) expect(answer.error.code).toBe(row.code)
      if (row.message) expect(answer.error.message.startsWith(row.message), answer.error.message).toBe(true)
    })
  }

  it('normalises tags as the service does', async () => {
    const res = await mock('/api/profiles/p-hindi/posts', { method: 'POST', headers: { 'X-NewsDesk': '1' }, body: JSON.stringify({ tags: [' बारिश  ख़बर ', 'बारिश ख़बर', ''] }) })
    expect((await res.json()).tags).toEqual(['बारिश ख़बर'])
  })

  it('pages a story’s history with a total', async () => {
    const save = (revision: number, n: number) =>
      mock('/api/posts/p-hindi-s3', { method: 'PATCH', headers: { 'X-NewsDesk': '1' }, body: JSON.stringify({ revision, title: `v${n}`, reason: 'manual' }) })
    let revision = 3
    for (let n = 0; n < 60; n++) revision = (await (await save(revision, n)).json()).revision
    const page = await (await mock('/api/posts/p-hindi-s3/versions?limit=20&offset=40', {})).json()
    expect(page.total).toBe(50) // the newest 50: these were all made today
    expect(page.items).toHaveLength(10)
    expect(page.items[0].content).toBeUndefined()
    const first = await (await mock('/api/posts/p-hindi-s3/versions', {})).json()
    expect(first.items).toHaveLength(50)
  })
})

describe('history is kept as the service keeps it', () => {
  it('keeps the newest 50 and one a day for 30 days', () => {
    const now = Date.UTC(2026, 11, 15, 12)
    const versions: PostVersion[] = []
    for (let day = 0; day < 60; day++)
      for (let i = 0; i < 4; i++)
        versions.push({ id: versions.length, postId: 'p', title: '', reason: 'autosave', createdAt: new Date(now - day * 86_400_000 - i * 60_000).toISOString() })
    const kept = keepVersions(versions, now)
    // 50 newest cover days 0 to 12; then one a day for days 13 to 30 (day 30 only if within 30 days).
    expect(kept.slice(0, 50)).toEqual(versions.slice(0, 50))
    expect(kept.length).toBeGreaterThanOrEqual(67)
    expect(kept.length).toBeLessThanOrEqual(68)
    expect(kept.every((v) => Date.parse(v.createdAt) >= now - 31 * 86_400_000)).toBe(true)
  })
})

// Rules of routes that live in server.ts (the lead's file). These test the checks themselves;
// the report of package O asks for server.ts to call them.
describe('profile and settings rules', () => {
  const refused = (f: () => unknown) => {
    try {
      f()
    } catch (e) {
      return e instanceof R.Refused ? `${e.status} ${e.message}` : String(e)
    }
    return 'accepted'
  }
  const cases: [string, () => unknown, string][] = [
    ['empty address', () => R.siteAddress('  '), '400 Enter the address of the site.'],
    ['very long address', () => R.siteAddress(`https://${long(2000)}.example`), '400 Enter the address of the site.'],
    ['address', () => R.siteAddress('news.example'), 'accepted'],
    ['empty name', () => R.profilePatch({ label: '  ' }), '400 Enter a name.'],
    ['long name', () => R.profilePatch({ label: long(101) }), '400 The name can have at most 100 characters.'],
    ['Hindi name of 100 letters', () => R.profilePatch({ label: 'ख'.repeat(100) }), 'accepted'],
    ['bad colour', () => R.profilePatch({ color: 'red; x' }), '400 The colour is not valid.'],
    ['other profile fields', () => R.profilePatch({ status: 'connected' }), '400 The request is not valid.'],
    ['theme', () => R.settingsPatch({ theme: 'blue' }), '400 The theme must be system, light or dark.'],
    ['missed schedule', () => R.settingsPatch({ missedSchedule: 'skip' }), '400 Missed schedule must be ask or publish.'],
    ['history days', () => R.settingsPatch({ autosaveHistoryDays: 0 }), '400 Autosave history must be between 1 and 3650 days.'],
    ['AI model', () => R.settingsPatch({ aiModel: long(201) }), '400 The AI model name is too long.'],
    ['AI address', () => R.settingsPatch({ aiBaseUrl: 'ftp://x' }), '400 Enter the full AI address, such as https://host/v1.'],
    ['private http address', () => R.settingsPatch({ aiBaseUrl: 'http://192.168.1.20:11434/v1' }), 'accepted'],
    ['stored key flag', () => R.settingsPatch({ aiKeySet: true }), '400 The request is not valid.'],
    ['active profile', () => R.settingsPatch({ activeProfileId: 'x' }), '400 The request is not valid.'],
    ['update check setting', () => R.settingsPatch({ checkUpdates: false }), 'accepted'],
    ['update version', () => R.updateVersion({ version: '2' }), '400 The version is not valid.'],
    ['manual without password', () => R.manualSignIn({ username: 'asha', appPassword: ' ' }), '400 Enter the username and the application password.'],
  ]
  for (const [name, f, want] of cases) it(name, () => expect(refused(f)).toBe(want))
})
