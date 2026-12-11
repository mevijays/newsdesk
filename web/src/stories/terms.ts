import { stories } from '../api/stories'
import type { Term } from '../api/types'
import { useProfile } from '../state/profile'
import { useLive } from '../state/sync'

export function useTerms(taxonomy: Term['taxonomy']) {
  const profile = useProfile()
  return useLive((signal) => stories.terms(profile.id, taxonomy, { signal }), [profile.id, taxonomy]).data ?? []
}

export interface TreeItem {
  term: Term
  depth: number
}

/** Categories in tree order, parents before children, each level by name. */
export function categoryTree(terms: Term[]): TreeItem[] {
  const children = new Map<number, Term[]>()
  const ids = new Set(terms.map((t) => t.wpId))
  for (const t of terms) {
    const parent = ids.has(t.parentId) ? t.parentId : 0
    children.set(parent, [...(children.get(parent) ?? []), t])
  }
  const out: TreeItem[] = []
  const walk = (parent: number, depth: number) => {
    for (const t of (children.get(parent) ?? []).sort((a, b) => a.name.localeCompare(b.name))) {
      out.push({ term: t, depth })
      if (depth < 10) walk(t.wpId, depth + 1)
    }
  }
  walk(0, 0)
  return out
}
