import type { Post, PostFields } from '../api/types'

/** The parts of a story the writer changes. Unlike in Post, the text is always there. */
export type Fields = Required<PostFields>
export type Edits = Partial<Fields>

/** A story as loaded on its own, not from a list. */
export type FullPost = Post & { content: string }

export const FIELD_NAMES = [
  'title',
  'content',
  'excerpt',
  'slug',
  'featuredMediaId',
  'categories',
  'tags',
  'format',
  'sticky',
  'meta',
] as const satisfies readonly (keyof Fields)[]

export const withText = (p: Post): FullPost => ({
  ...p,
  content: p.content ?? '',
  categories: p.categories ?? [],
  tags: p.tags ?? [],
  meta: p.meta ?? {},
})

export const fieldsOf = (p: FullPost): Fields =>
  Object.fromEntries(FIELD_NAMES.map((k) => [k, p[k]])) as unknown as Fields

const sorted = (_: string, v: unknown) =>
  v && typeof v === 'object' && !Array.isArray(v) ? Object.fromEntries(Object.entries(v).sort(([a], [b]) => (a < b ? -1 : 1))) : v

export const same = (a: unknown, b: unknown) =>
  a === b || (typeof a === 'object' && typeof b === 'object' && JSON.stringify(a, sorted) === JSON.stringify(b, sorted))

/** The edits that really differ from the story. */
export function differing(edits: Edits, from: Fields): Edits {
  return Object.fromEntries(Object.entries(edits).filter(([k, v]) => v !== undefined && !same(v, from[k as keyof Fields])))
}

const placeholder = /newsdesk-media:\/\/[a-z0-9]+|"nd:[a-z0-9]+"|wp-image-nd:[a-z0-9]+/g
const escape = (s: string) => s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')

/**
 * True when `after` is `before` with images that have reached the site, see internal/core/mediaref.go.
 * Such a change is not worth a question: the next send replaces the placeholders again.
 */
export function onlyImagesMoved(before: string, after: string): boolean {
  const marks = before.match(placeholder)
  if (!marks) return false
  const real = marks.map((m) =>
    m.startsWith('"') ? `(?:${escape(m)}|\\d+)` : m.startsWith('wp-image') ? `(?:${escape(m)}|wp-image-\\d+)` : '[^"]+',
  )
  const pattern = before.split(placeholder).map((text, i) => escape(text) + (real[i] ?? ''))
  return new RegExp(`^${pattern.join('')}$`).test(after)
}
