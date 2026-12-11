import { profilePath, request, type RequestOptions } from './client'
import type {
  Conflict,
  OutboxEntry,
  Post,
  PostCounts,
  PostFields,
  PostPage,
  PostStatus,
  PostVersion,
  SitePost,
  SubmitRequest,
  SyncState,
  SyncStatus,
  Term,
} from './types'

export interface PostQuery {
  status?: PostStatus[]
  sync?: SyncState[]
  author?: number
  category?: number
  search?: string
  sort?: 'updated' | 'title' | 'scheduled' | 'published'
  asc?: boolean
  limit?: number
  offset?: number
}

export type PostPatch = Partial<PostFields> & { revision: number; reason?: 'autosave' | 'manual' | 'before_ai' }
export type Resolution = 'mine' | 'theirs' | 'copy'

/** "?a=1&b=2&b=3", or "" when nothing is set. */
export function queryString(values: Record<string, string | number | boolean | string[] | undefined>): string {
  const q = new URLSearchParams()
  for (const [key, value] of Object.entries(values)) {
    if (Array.isArray(value)) value.forEach((v) => q.append(key, v))
    else if (value === true) q.set(key, '1')
    else if (value) q.set(key, String(value))
  }
  return q.size ? `?${q}` : ''
}

// Go writes an empty list as null in some places.
const items = <T>(r: { items: T[] | null }) => r.items ?? []
const paged = <T>(r: { items: T[] | null; total: number }) => ({ items: r.items ?? [], total: r.total })

const post = (id: string) => `/api/posts/${encodeURIComponent(id)}`
const act = (id: string, action: string, body?: unknown) => request<Post>('POST', `${post(id)}/${action}`, body)

export const stories = {
  list: (profileId: string, q: PostQuery, o?: RequestOptions) =>
    request<PostPage>('GET', `${profilePath(profileId)}/posts${queryString({ ...q })}`, undefined, o).then(paged),
  counts: (profileId: string, o?: RequestOptions) =>
    request<PostCounts>('GET', `${profilePath(profileId)}/posts/counts`, undefined, o),
  create: (profileId: string, fields: Partial<PostFields> = {}) =>
    request<Post>('POST', `${profilePath(profileId)}/posts`, fields),

  get: (id: string, o?: RequestOptions) => request<Post>('GET', post(id), undefined, o),
  save: (id: string, patch: PostPatch, o?: RequestOptions) => request<Post>('PATCH', post(id), patch, o),
  remove: (id: string) => request<void>('DELETE', post(id)),
  submit: (id: string, body: SubmitRequest) => act(id, 'submit', body),
  cancel: (id: string) => act(id, 'cancel'),
  retry: (id: string) => act(id, 'retry'),
  trash: (id: string) => act(id, 'trash'),
  restore: (id: string) => act(id, 'restore'),
  duplicate: (id: string) => act(id, 'duplicate'),

  conflict: (id: string, o?: RequestOptions) => request<Conflict>('GET', `${post(id)}/conflict`, undefined, o),
  resolve: (id: string, choice: Resolution) =>
    request<{ post: Post; copyId?: string }>('POST', `${post(id)}/conflict`, { choice }),

  versions: (id: string, o?: RequestOptions) =>
    request<{ items: PostVersion[] | null }>('GET', `${post(id)}/versions`, undefined, o).then(items),
  version: (id: string, version: number, o?: RequestOptions) =>
    request<PostVersion>('GET', `${post(id)}/versions/${version}`, undefined, o),

  terms: (profileId: string, taxonomy: Term['taxonomy'], o?: RequestOptions) =>
    request<{ items: Term[] | null }>('GET', `${profilePath(profileId)}/terms?taxonomy=${taxonomy}`, undefined, o).then(items),

  searchSite: (profileId: string, search: string, page: number, o?: RequestOptions) =>
    request<{ items: SitePost[] | null; total: number }>(
      'GET',
      `${profilePath(profileId)}/site-posts${queryString({ search, page })}`,
      undefined,
      o,
    ).then(paged),
  importFromSite: (profileId: string, wpId: number) =>
    request<Post>('POST', `${profilePath(profileId)}/site-posts/${wpId}/import`),
}

export const sync = {
  status: (profileId: string) => request<SyncStatus>('GET', `${profilePath(profileId)}/sync`),
  now: (profileId: string) => request<void>('POST', `${profilePath(profileId)}/sync`),
  outbox: (profileId: string, o?: RequestOptions) =>
    request<{ items: OutboxEntry[] | null }>('GET', `${profilePath(profileId)}/outbox`, undefined, o).then(items),
}
