// The pre-publish checklist: what to look at before readers see the story. Every
// item is advice. Nothing here stops publishing.

import type { LinkCheck, Media, PostMeta, Profile, Term } from '../../api/types'
import { seoOf, visibleLength } from '../../companion/seo'
import { parseHtml } from '../../editor/html'
import { plainText } from '../../editor/text'
import { siteHasSEO } from '../../lib/abilities'
import { findInstructions } from '../../editor/instructionText'

/** Where a Fix takes the writer. Editor targets are found again by what they contain. */
export type FixTarget =
  | { kind: 'headline' }
  | { kind: 'featured' }
  | { kind: 'featuredAlt' }
  | { kind: 'categories' }
  | { kind: 'excerpt' }
  | { kind: 'seo' }
  | { kind: 'body' }
  | { kind: 'image'; src: string }
  | { kind: 'link'; href: string }
  | { kind: 'heading'; index: number }
  | { kind: 'text'; find: string }

export type CheckId =
  | 'headline'
  | 'headlineLength'
  | 'body'
  | 'featured'
  | 'alt'
  | 'category'
  | 'template'
  | 'emptyHeading'
  | 'emptyLink'
  | 'brokenLink'
  | 'excerpt'
  | 'seo'

export interface CheckItem {
  /** Unique within one list; broken links add the address. */
  key: string
  id: CheckId
  ok: boolean
  /** Good to have, not a mistake. */
  suggestion?: boolean
  text: string
  /** Text written by the writer, shown as it is, such as a link's words. */
  quote?: string
  /** A link's address. */
  address?: string
  fix?: FixTarget
}

/** Headlines longer than this are often cut in lists and when shared. Devanagari letters are wider. */
export const HEADLINE_LIMIT = { latin: 70, hindi: 60 } as const

export interface StoryForCheck {
  title: string
  content: string
  excerpt: string
  featuredMediaId: string
  categories: number[]
  meta: PostMeta
}

export interface CheckInput {
  story: StoryForCheck
  /** The featured image, once loaded. null when there is none or it is not on this computer. */
  featured: Media | null
  categories: Term[]
  profile: Pick<Profile, 'hasCompanion' | 'siteUrl'>
  /** Results of the link check, by address; missing while checking or offline. */
  links?: ReadonlyMap<string, LinkCheck>
}

/** True for the category WordPress gives a story that has none: "Uncategorized" unless the site renamed it. */
export function isDefaultCategory(t: Pick<Term, 'slug' | 'name'>): boolean {
  return /^uncategori[sz]ed(-\d+)?$/i.test(t.slug) || /^(uncategori[sz]ed|अवर्गीकृत)$/i.test(t.name.trim())
}

/** Hindi headlines get the shorter limit: by the story language, or for Auto, by the letters used. */
export function isHindi(title: string, language: PostMeta['language']): boolean {
  if (language === 'hi') return true
  if (language === 'en' || language === 'hinglish') return false
  const devanagari = title.match(/[ऀ-ॿ]/g)?.length ?? 0
  const latin = title.match(/[a-z]/gi)?.length ?? 0
  return devanagari > latin
}

export function headlineLimit(title: string, language: PostMeta['language']): number {
  return isHindi(title, language) ? HEADLINE_LIMIT.hindi : HEADLINE_LIMIT.latin
}

export interface StoryLink {
  /** As written in the story. */
  href: string
  /** Absolute, as a reader's browser would open it. */
  url: string
  text: string
}

export interface StoryParts {
  links: StoryLink[]
  /** Links with an empty address, by their words. */
  emptyLinks: string[]
  /** src of each image without a description, in order. */
  imagesWithoutAlt: string[]
  emptyHeadings: number
  hasMedia: boolean
  text: string
}

const SKIPPED = /^(#|mailto:|tel:|sms:|javascript:|data:)/i

/** Reads the parts of the story text the checklist looks at. Parsing happens in a template: nothing loads or runs. */
export function readStory(content: string, siteUrl: string): StoryParts {
  const root = parseHtml(content)
  const links: StoryLink[] = []
  const emptyLinks: string[] = []
  const seen = new Set<string>()
  for (const a of root.querySelectorAll('a')) {
    const text = (a.textContent ?? '').replace(/\s+/g, ' ').trim() || (a.querySelector('img') ? 'a picture' : '')
    const href = a.getAttribute('href')?.trim() ?? ''
    if (!href) {
      emptyLinks.push(text)
      continue
    }
    if (SKIPPED.test(href)) continue
    let url: URL
    try {
      url = new URL(href, siteUrl || undefined)
    } catch {
      links.push({ href, url: href, text }) // the service says it is not a web address
      continue
    }
    if (url.protocol !== 'http:' && url.protocol !== 'https:') continue
    url.hash = ''
    if (seen.has(url.href)) continue
    seen.add(url.href)
    links.push({ href, url: url.href, text })
  }
  const imagesWithoutAlt = [...root.querySelectorAll('img')].filter((img) => !img.getAttribute('alt')?.trim()).map((img) => img.getAttribute('src') ?? '')
  const emptyHeadings = [...root.querySelectorAll('h1, h2, h3, h4, h5, h6')].filter((h) => !h.textContent?.trim()).length
  const hasMedia = !!root.querySelector('img, video, audio, iframe, figure.wp-block-embed')
  return { links, emptyLinks, imagesWithoutAlt, emptyHeadings, hasMedia, text: plainText(content) }
}

const count = (n: number, one: string, many: string) => `${n} ${n === 1 ? one : many}`

const linkProblem: Record<string, string> = {
  not_found: 'A link does not work: the page is not there.',
  server: 'A link does not work: its site has a problem right now.',
  no_answer: 'A link does not work: its site did not answer.',
  bad_url: 'A link is not a complete web address.',
}

/** Every check, passed or not, in the order the writer should look at them. */
export function runChecklist({ story, featured, categories, profile, links }: CheckInput): CheckItem[] {
  const parts = readStory(story.content, profile.siteUrl)
  const items: CheckItem[] = []
  const add = (item: Omit<CheckItem, 'key'> & { key?: string }) => items.push({ key: item.id, ...item })

  const title = story.title.trim()
  add(title ? { id: 'headline', ok: true, text: 'The story has a headline.' } : { id: 'headline', ok: false, text: 'The story has no headline.', fix: { kind: 'headline' } })
  if (title) {
    const n = visibleLength(title)
    const limit = headlineLimit(title, story.meta.language)
    add(
      n <= limit
        ? { id: 'headlineLength', ok: true, text: `The headline is ${n} characters long. Up to about ${limit} fit well.` }
        : {
            id: 'headlineLength',
            ok: false,
            text: `The headline is ${n} characters long. Up to about ${limit} fit well; longer ones are often cut off in lists and when shared.`,
            fix: { kind: 'headline' },
          },
    )
  }

  const bodyEmpty = !parts.text.trim() && !parts.hasMedia
  add(bodyEmpty ? { id: 'body', ok: false, text: 'The story text is empty.', fix: { kind: 'body' } } : { id: 'body', ok: true, text: 'The story has text.' })

  if (!story.featuredMediaId) add({ id: 'featured', ok: false, text: 'There is no featured image.', fix: { kind: 'featured' } })
  else add({ id: 'featured', ok: true, text: 'A featured image is chosen.' })

  const altMissing = parts.imagesWithoutAlt.length + (featured && !featured.altText.trim() ? 1 : 0)
  if (featured && !featured.altText.trim())
    add({ key: 'alt-featured', id: 'alt', ok: false, text: 'The featured image has no description (alt text) for people who cannot see it.', fix: { kind: 'featuredAlt' } })
  if (parts.imagesWithoutAlt.length) {
    const n = parts.imagesWithoutAlt.length
    add({
      id: 'alt',
      ok: false,
      text: `${count(n, 'picture in the text has', 'pictures in the text have')} no description (alt text) for people who cannot see ${n === 1 ? 'it' : 'them'}.`,
      fix: { kind: 'image', src: parts.imagesWithoutAlt[0]! },
    })
  }
  if (!altMissing) add({ id: 'alt', ok: true, text: 'Every picture has a description.' })

  const real = categories.filter((c) => !isDefaultCategory(c))
  if (real.length) {
    const chosen = categories.filter((c) => story.categories.includes(c.wpId))
    const good = chosen.some((c) => !isDefaultCategory(c))
    const fallback = categories.find(isDefaultCategory)?.name
    add(
      good
        ? { id: 'category', ok: true, text: 'A category is chosen.' }
        : {
            id: 'category',
            ok: false,
            text: chosen.length
              ? `Only the site’s default category is chosen (${chosen[0]!.name}). Readers find the story more easily in a real one.`
              : `No category is chosen. The site puts the story in its default category${fallback ? ` (${fallback})` : ''}.`,
            fix: { kind: 'categories' },
          },
    )
  }

  const inTitle = findInstructions(story.title)
  const inText = findInstructions(parts.text)
  const leftovers = [...inTitle, ...inText, ...findInstructions(story.excerpt)]
  add(
    leftovers.length
      ? {
          id: 'template',
          ok: false,
          text: `${count(leftovers.length, 'instruction from the template is', 'instructions from the template are')} still in the story. Replace ${leftovers.length === 1 ? 'it' : 'them'} with your text.`,
          quote: leftovers[0],
          fix: inTitle.length ? { kind: 'headline' } : inText.length ? { kind: 'text', find: inText[0]! } : { kind: 'excerpt' },
        }
      : { id: 'template', ok: true, text: 'No template instructions are left.' },
  )

  if (parts.emptyHeadings)
    add({ id: 'emptyHeading', ok: false, text: `${count(parts.emptyHeadings, 'heading is', 'headings are')} empty.`, fix: { kind: 'heading', index: 0 } })
  if (parts.emptyLinks.length)
    add({
      id: 'emptyLink',
      ok: false,
      text: `${count(parts.emptyLinks.length, 'link has', 'links have')} no address.`,
      quote: parts.emptyLinks[0] || undefined,
      fix: { kind: 'link', href: '' },
    })
  if (!parts.emptyHeadings && !parts.emptyLinks.length) add({ id: 'emptyHeading', ok: true, text: 'No empty headings or links.' })

  if (links) {
    for (const l of parts.links) {
      const r = links.get(l.url)
      if (!r || r.ok || r.problem === 'unchecked' || r.problem === '') continue
      add({ key: `link:${l.url}`, id: 'brokenLink', ok: false, text: linkProblem[r.problem] ?? linkProblem.no_answer!, quote: l.text || undefined, address: l.href, fix: { kind: 'link', href: l.href } })
    }
  }

  add(
    story.excerpt.trim()
      ? { id: 'excerpt', ok: true, suggestion: true, text: 'The story has a summary.' }
      : { id: 'excerpt', ok: false, suggestion: true, text: 'There is no summary. The site uses the first lines instead.', fix: { kind: 'excerpt' } },
  )

  if (siteHasSEO(profile, story.meta)) {
    const seo = seoOf(story.meta)
    const missing = [!seo.title.trim() && 'title', !seo.description.trim() && 'description'].filter(Boolean)
    add(
      missing.length
        ? { id: 'seo', ok: false, suggestion: true, text: `There is no SEO ${missing.join(' or ')}. Search engines then pick their own.`, fix: { kind: 'seo' } }
        : { id: 'seo', ok: true, suggestion: true, text: 'The SEO title and description are filled in.' },
    )
  }
  return items
}

/** The links worth checking, and those beyond the most one check takes. */
export function linksToCheck(content: string, siteUrl: string, max: number): { urls: string[]; skipped: number } {
  const valid = readStory(content, siteUrl).links.map((l) => l.url)
  return { urls: valid.slice(0, max), skipped: Math.max(0, valid.length - max) }
}
