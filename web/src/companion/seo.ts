import type { PostMeta, SEOFields } from '../api/types'

/** Lengths search engines show before cutting text off, as commonly advised. */
export const SEO_TITLE_GOOD = 60
export const SEO_DESCRIPTION_MIN = 70
export const SEO_DESCRIPTION_GOOD = 160
/** What the companion plugin accepts. */
export const SEO_LIMITS = { title: 300, description: 1000, focusKeyword: 200 } as const

export const pluginNames: Record<SEOFields['plugin'], string> = { yoast: 'Yoast SEO', rankmath: 'Rank Math', none: '' }

const empty: SEOFields = { plugin: 'none', title: '', description: '', focusKeyword: '' }

/** The story's SEO fields; a story without them gets empty ones. plugin is what the site had at the last sync, or undefined. */
export function seoOf(meta: PostMeta): SEOFields & { known: boolean } {
  const raw = meta.seo as Partial<SEOFields> | undefined
  if (!raw || typeof raw !== 'object') return { ...empty, known: false }
  const text = (v: unknown) => (typeof v === 'string' ? v : '')
  const plugin = raw.plugin === 'yoast' || raw.plugin === 'rankmath' || raw.plugin === 'none' ? raw.plugin : 'none'
  return { plugin, title: text(raw.title), description: text(raw.description), focusKeyword: text(raw.focusKeyword), known: !!raw.plugin }
}

/** meta with seo changed. The plugin name is kept: the site sets it. */
export function withSEO(meta: PostMeta, change: Partial<Omit<SEOFields, 'plugin'>>): PostMeta {
  const { known: _k, ...current } = seoOf(meta)
  const raw = meta.seo as Partial<SEOFields> | undefined
  const next: Partial<SEOFields> = { ...current, ...change }
  if (!raw?.plugin) delete next.plugin
  return { ...meta, seo: next }
}

/** Visible characters, so that a Hindi letter with its vowel sign counts once. */
export function visibleLength(text: string): number {
  if (typeof Intl !== 'undefined' && 'Segmenter' in Intl) {
    let n = 0
    for (const _ of new Intl.Segmenter(undefined, { granularity: 'grapheme' }).segment(text)) n++
    return n
  }
  return Array.from(text).length
}

export type Advice = { tone: 'ok' | 'warn' | 'neutral'; text: string }

export function titleAdvice(title: string, headline: string): Advice {
  const n = visibleLength(title.trim())
  if (!n) return { tone: 'neutral', text: `Empty: the site uses the headline${headline.trim() ? '' : ' once there is one'}.` }
  if (n > SEO_TITLE_GOOD) return { tone: 'warn', text: `${n} characters. Search results show about ${SEO_TITLE_GOOD}; the rest may be cut off.` }
  return { tone: 'ok', text: `${n} characters. Good: up to about ${SEO_TITLE_GOOD} fit in search results.` }
}

export function descriptionAdvice(description: string): Advice {
  const n = visibleLength(description.trim())
  if (!n) return { tone: 'neutral', text: 'Empty: search engines pick a passage from the story.' }
  if (n < SEO_DESCRIPTION_MIN) return { tone: 'warn', text: `${n} characters. A little short: aim for ${SEO_DESCRIPTION_MIN} to ${SEO_DESCRIPTION_GOOD}.` }
  if (n > SEO_DESCRIPTION_GOOD) return { tone: 'warn', text: `${n} characters. Search results show about ${SEO_DESCRIPTION_GOOD}; the rest may be cut off.` }
  return { tone: 'ok', text: `${n} characters. Good length.` }
}

/** Which plugin gets the fields, in the user's words. */
export function destination(seo: SEOFields & { known: boolean }): string {
  if (!seo.known) return 'They are sent to the site’s SEO plugin, if it has one, together with the story.'
  if (seo.plugin === 'none') return 'The site has no SEO plugin that NewsDesk knows (Yoast SEO or Rank Math), so these stay on this computer.'
  return `Sent to ${pluginNames[seo.plugin]} on the site together with the story.`
}
