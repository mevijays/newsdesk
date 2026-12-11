import type { PostQuery } from '../../api/stories'
import type { PostCounts, PostStatus } from '../../api/types'

export const PAGE_SIZE = 50

export const tabs = [
  { id: 'all', label: 'All' },
  { id: 'draft', label: 'Drafts' },
  { id: 'pending', label: 'In review' },
  { id: 'future', label: 'Scheduled' },
  { id: 'publish', label: 'Published' },
  { id: 'trash', label: 'Trash' },
  { id: 'attention', label: 'Needs attention' },
] as const
export type Tab = (typeof tabs)[number]['id']

const statuses: Record<Tab, PostStatus[] | undefined> = {
  all: ['draft', 'pending', 'future', 'publish', 'private'],
  draft: ['draft'],
  pending: ['pending'],
  future: ['future'],
  publish: ['publish', 'private'],
  trash: ['trash'],
  attention: undefined,
}

export const sorts = [
  { id: 'updated', label: 'Last changed' },
  { id: 'title', label: 'Headline, A to Z' },
  { id: 'scheduled', label: 'Publishing time' },
  { id: 'published', label: 'Published, newest first' },
] as const

export interface ListView {
  tab: Tab
  search: string
  mine: boolean
  category: number
  sort: PostQuery['sort']
  page: number
}

export function readView(params: URLSearchParams): ListView {
  const tab = tabs.find((t) => t.id === params.get('tab'))?.id ?? 'all'
  const sort = sorts.find((s) => s.id === params.get('sort'))?.id ?? (tab === 'future' ? 'scheduled' : 'updated')
  return {
    tab,
    search: params.get('q') ?? '',
    mine: params.get('who') === 'mine',
    category: Number(params.get('cat')) || 0,
    sort,
    page: Math.max(1, Number(params.get('page')) || 1),
  }
}

export function writeView(v: ListView): URLSearchParams {
  const p = new URLSearchParams()
  if (v.tab !== 'all') p.set('tab', v.tab)
  if (v.search) p.set('q', v.search)
  if (v.mine) p.set('who', 'mine')
  if (v.category) p.set('cat', String(v.category))
  if (v.sort !== readView(new URLSearchParams(v.tab === 'all' ? '' : `tab=${v.tab}`)).sort) p.set('sort', v.sort!)
  if (v.page > 1) p.set('page', String(v.page))
  return p
}

export function toQuery(v: ListView, userId: number): PostQuery {
  return {
    status: statuses[v.tab],
    sync: v.tab === 'attention' ? ['conflict', 'error'] : undefined,
    search: v.search.trim() || undefined,
    author: v.mine ? userId : undefined,
    category: v.category || undefined,
    sort: v.sort,
    // Times to come read best soonest first.
    asc: v.sort === 'title' || v.sort === 'scheduled',
    limit: PAGE_SIZE,
    offset: (v.page - 1) * PAGE_SIZE,
  }
}

export function tabCount(tab: Tab, counts: PostCounts | undefined): number | undefined {
  if (!counts) return undefined
  if (tab === 'attention') return (counts.sync.conflict ?? 0) + (counts.sync.error ?? 0)
  return statuses[tab]!.reduce((n, s) => n + (counts.status[s] ?? 0), 0)
}
