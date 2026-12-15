import { MAX_LINK_CHECK, type LinkCheck, type LinkProblem } from '../types'
import type { MockContext, MockRoute } from './m3'
import { Refused } from './newsroom'

// Milestone 4 mock routes (package M). Words in a link's address choose the answer:
// "missing" or "404" not found, "broken" or "500" a server problem, "nobody" no answer,
// "private" or "403" refused (unchecked), "moved" a redirect to a working page, "slow" a two-second wait.

const answer = (url: string): Omit<LinkCheck, 'url'> => {
  let u: URL
  try {
    u = new URL(url)
  } catch {
    return { ok: false, status: 0, problem: 'bad_url', finalUrl: '' }
  }
  if ((u.protocol !== 'http:' && u.protocol !== 'https:') || u.username || u.password || !u.hostname)
    return { ok: false, status: 0, problem: 'bad_url', finalUrl: '' }
  const has = (...words: string[]) => words.some((w) => url.toLowerCase().includes(w))
  const fail = (status: number, problem: LinkProblem) => ({ ok: false, status, problem, finalUrl: '' })
  if (has('missing', '404')) return fail(404, 'not_found')
  if (has('broken', '500')) return fail(500, 'server')
  if (has('nobody')) return fail(0, 'no_answer')
  if (has('private', '403')) return fail(403, 'unchecked')
  if (has('moved')) return { ok: true, status: 200, problem: '', finalUrl: url.replace('moved', 'new-home') }
  return { ok: true, status: 200, problem: '', finalUrl: '' }
}

export function m4Routes(m: MockContext): MockRoute[] {
  return [
    [
      'POST',
      /^links\/check$/,
      async (_, body: { urls?: unknown }) => {
        const urls = body.urls
        if (!Array.isArray(urls) || !urls.length || urls.some((u) => typeof u !== 'string'))
          throw new Refused(400, 'invalid', 'Send at least one link to check.')
        if (urls.length > MAX_LINK_CHECK) throw new Refused(400, 'invalid', `Check at most ${MAX_LINK_CHECK} links at a time.`)
        if (m.flags.includes('offline')) throw new Refused(503, 'offline', 'This computer has no internet connection, so the links were not checked.')
        if (urls.some((u) => u.includes('slow'))) await new Promise((r) => setTimeout(r, 2000))
        return urls.map((url: string) => ({ url, ...answer(url) }))
      },
    ],
  ]
}
