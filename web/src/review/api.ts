import { request, type RequestOptions } from '../api/client'
import { stories } from '../api/stories'
import type { Post, RemoteRevision, ReviewDecision, ReviewNote } from '../api/types'

const post = (id: string) => `/api/posts/${encodeURIComponent(id)}`

/** The longest note the site's NewsDesk plugin takes, in characters. */
export const MAX_NOTE = 2000

export const reviews = {
  decide: (id: string, decision: ReviewDecision) => request<Post>('POST', `${post(id)}/review`, decision),
  /** Also asks the service to look for new notes on the site. */
  notes: (id: string, o?: RequestOptions) =>
    request<ReviewNote[] | null>('GET', `${post(id)}/notes`, undefined, o).then((n) => n ?? []),
  addNote: (id: string, body: string) => request<ReviewNote>('POST', `${post(id)}/notes`, { body }),
  /** Needs the site: ApiError "offline" without it, "not_on_site_yet" for a story only here. */
  revisions: (id: string, o?: RequestOptions) =>
    request<RemoteRevision[] | null>('GET', `${post(id)}/revisions`, undefined, o).then((r) => r ?? []),
}

/** The service's largest page, and the most queue stories read at once. */
const PAGE = 200
const MAX_QUEUE = 1000

/** Stories in review on this computer, newest change first, up to a limit no desk reaches. */
export const pendingStories = async (profileId: string, o?: RequestOptions) => {
  const out: Post[] = []
  for (let offset = 0; offset < MAX_QUEUE; offset += PAGE) {
    const page = await stories.list(profileId, { status: ['pending'], sort: 'updated', limit: PAGE, offset }, o)
    out.push(...page.items)
    if (page.items.length < PAGE || out.length >= page.total) break
  }
  return out
}

/** Stories this account sent that are, or lately were, in review: newest first. */
export const sentStories = (profileId: string, authorId: number, o?: RequestOptions) =>
  stories.list(profileId, { status: ['pending', 'draft', 'future', 'publish'], author: authorId, sort: 'updated', limit: 30 }, o).then((p) => p.items)
