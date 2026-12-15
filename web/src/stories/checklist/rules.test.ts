import { describe, expect, it } from 'vitest'
import type { LinkCheck, Media, Term } from '../../api/types'
import { headlineLimit, isDefaultCategory, isHindi, linksToCheck, readStory, runChecklist, type CheckInput, type StoryForCheck } from './rules'

const p = (html: string) => `<!-- wp:paragraph -->\n<p>${html}</p>\n<!-- /wp:paragraph -->`
const term = (wpId: number, name: string, slug = name.toLowerCase()): Term => ({ profileId: 'p', wpId, taxonomy: 'category', name, slug, parentId: 0, count: 1 })
const categories = [term(1, 'Uncategorized'), term(2, 'Politics'), term(3, 'Sport')]
const image = (alt: string): Media =>
  ({ id: 'm1', altText: alt, profileId: 'p', wpId: 0, sha256: '', fileName: 'a.jpg', mime: 'image/jpeg', width: 1, height: 1, size: 1, caption: '', credit: '', remoteUrl: '', uploadState: 'local', createdAt: '' }) as Media

const good: StoryForCheck = {
  title: 'Monsoon arrives early: schools shut in four districts',
  content: p('Heavy rain closed schools. <a href="https://imd.gov.in/report">The weather office</a> says more is coming.'),
  excerpt: 'Schools are shut in four districts.',
  featuredMediaId: 'm1',
  categories: [2],
  meta: { language: 'en' },
}

const run = (story: Partial<StoryForCheck> = {}, more: Partial<CheckInput> = {}) =>
  runChecklist({ story: { ...good, ...story }, featured: image('Flooded road'), categories, profile: { hasCompanion: false, siteUrl: 'https://news.example' }, ...more })
const failing = (items: ReturnType<typeof run>) => items.filter((i) => !i.ok).map((i) => i.id)

describe('checklist', () => {
  it('passes a complete story', () => {
    const items = run()
    expect(failing(items)).toEqual([])
    expect(items.every((i) => i.text.length > 0)).toBe(true)
  })

  it('finds a missing headline, text, featured image and summary, each with a place to fix it', () => {
    const items = run({ title: ' ', content: '', featuredMediaId: '', excerpt: '' }, { featured: null })
    expect(failing(items)).toEqual(['headline', 'body', 'featured', 'excerpt'])
    expect(items.find((i) => i.id === 'headline')?.fix).toEqual({ kind: 'headline' })
    expect(items.find((i) => i.id === 'featured')?.fix).toEqual({ kind: 'featured' })
    expect(items.find((i) => i.id === 'body')?.fix).toEqual({ kind: 'body' })
    // A missing summary is a suggestion, not a mistake.
    expect(items.find((i) => i.id === 'excerpt')).toMatchObject({ suggestion: true, fix: { kind: 'excerpt' } })
  })

  it('counts a story with only a picture as not empty', () => {
    const content = `<!-- wp:image {"id":5} -->\n<figure class="wp-block-image"><img src="https://news.example/a.jpg" alt="Rain" class="wp-image-5"/></figure>\n<!-- /wp:image -->`
    expect(failing(run({ content }))).toEqual([])
  })

  it('asks for descriptions of the featured image and of pictures in the text', () => {
    const content = `${p('Text.')}\n\n<!-- wp:image -->\n<figure class="wp-block-image"><img src="newsdesk-media://m2" alt=""/></figure>\n<!-- /wp:image -->\n\n<!-- wp:image -->\n<figure class="wp-block-image"><img src="newsdesk-media://m3"/></figure>\n<!-- /wp:image -->`
    const alt = run({ content }, { featured: image(' ') }).filter((i) => i.id === 'alt')
    expect(alt.map((i) => i.fix)).toEqual([{ kind: 'featuredAlt' }, { kind: 'image', src: 'newsdesk-media://m2' }])
    expect(alt[1]!.text).toBe('2 pictures in the text have no description (alt text) for people who cannot see them.')
  })

  it('wants a category other than the site’s default', () => {
    expect(run({ categories: [] }).find((i) => i.id === 'category')).toMatchObject({ ok: false, fix: { kind: 'categories' } })
    expect(run({ categories: [] }).find((i) => i.id === 'category')!.text).toContain('(Uncategorized)')
    expect(run({ categories: [1] }).find((i) => i.id === 'category')!.text).toContain('Only the site’s default category')
    expect(run({ categories: [1, 3] }).find((i) => i.id === 'category')!.ok).toBe(true)
    // Before the first sync there are no categories to choose from: nothing to say.
    expect(run({ categories: [] }, { categories: [] }).find((i) => i.id === 'category')).toBeUndefined()
  })

  it('knows the default category by its slug, also when it is renamed or in Hindi', () => {
    expect(isDefaultCategory(term(1, 'Uncategorized'))).toBe(true)
    expect(isDefaultCategory(term(1, 'General', 'uncategorized'))).toBe(true)
    expect(isDefaultCategory(term(9, 'अवर्गीकृत', '%e0%a4%85'))).toBe(true)
    expect(isDefaultCategory(term(2, 'Politics'))).toBe(false)
  })

  it('counts headline length in visible letters, with a shorter limit for Hindi', () => {
    // Between 60 and 70 visible letters, and far more code units: a vowel sign or a conjunct is one letter.
    const hindi = 'मुख्यमंत्री ने बाढ़ प्रभावित ज़िलों के लिए राहत पैकेज की घोषणा की, चार ज़िलों में स्कूल अगले दो दिन बंद'
    const letters = [...new Intl.Segmenter('hi', { granularity: 'grapheme' }).segment(hindi)].length
    expect(hindi.length).toBeGreaterThan(letters)
    expect(letters).toBeGreaterThan(60)
    expect(letters).toBeLessThanOrEqual(70)
    const item = run({ title: hindi, meta: { language: 'auto' } }).find((i) => i.id === 'headlineLength')!
    expect(item).toMatchObject({ ok: false, fix: { kind: 'headline' } })
    expect(item.text).toContain(`${letters} characters`)
    expect(item.text).toContain('about 60')
    // The same length in English is fine.
    expect(run({ title: 'x'.repeat(letters) }).find((i) => i.id === 'headlineLength')!.ok).toBe(true)
    expect(run({ title: 'x'.repeat(71) }).find((i) => i.id === 'headlineLength')!.ok).toBe(false)
    // Hinglish is written in Latin letters and has the English limit.
    expect(headlineLimit('Mukhyamantri ne baadh ke liye rahat package ki ghoshna ki', 'hinglish')).toBe(70)
    expect(headlineLimit('Anything', 'hi')).toBe(60)
  })

  it('decides what is Hindi for Auto by the letters used', () => {
    expect(isHindi('बाढ़ से 12 ज़िले प्रभावित', 'auto')).toBe(true)
    expect(isHindi('IPL: मुंबई ने चेन्नई को हराया', 'auto')).toBe(true)
    expect(isHindi('Mumbai ne Chennai ko haraya', 'auto')).toBe(false)
    expect(isHindi('बाढ़', 'en')).toBe(false)
  })

  it('finds template instructions left in the headline, text or summary', () => {
    const text = run({ content: p('[[First paragraph: what happened.]] The bridge closed.') }).find((i) => i.id === 'template')!
    expect(text).toMatchObject({ ok: false, quote: '[[First paragraph: what happened.]]', fix: { kind: 'text', find: '[[First paragraph: what happened.]]' } })
    expect(run({ title: '[[Headline]]' }).find((i) => i.id === 'template')!.fix).toEqual({ kind: 'headline' })
    expect(run({ excerpt: 'Short [[summary]]' }).find((i) => i.id === 'template')!.fix).toEqual({ kind: 'excerpt' })
    // Ordinary brackets are the writer's own.
    expect(run({ content: p('He said [sic] and [1].') }).find((i) => i.id === 'template')!.ok).toBe(true)
  })

  it('finds empty headings and links without an address', () => {
    const content = `<!-- wp:heading -->\n<h2 class="wp-block-heading"> </h2>\n<!-- /wp:heading -->\n\n${p('See <a>this</a> and <a href="">that</a>.')}`
    const items = run({ content })
    expect(items.find((i) => i.id === 'emptyHeading')).toMatchObject({ ok: false, fix: { kind: 'heading', index: 0 } })
    expect(items.find((i) => i.id === 'emptyLink')).toMatchObject({ ok: false, quote: 'this', fix: { kind: 'link', href: '' } })
    expect(items.find((i) => i.id === 'emptyLink')!.text).toBe('2 links have no address.')
  })

  it('shows broken links with their words, and not those the site would not let us check', () => {
    const content = p('<a href="https://gone.example/a">Old report</a>, <a href="/about">about us</a>, <a href="https://x.example/private">X</a>, <a href="https://ok.example/">fine</a>')
    const answers: LinkCheck[] = [
      { url: 'https://gone.example/a', ok: false, status: 404, problem: 'not_found', finalUrl: '' },
      { url: 'https://news.example/about', ok: false, status: 500, problem: 'server', finalUrl: '' },
      { url: 'https://x.example/private', ok: false, status: 403, problem: 'unchecked', finalUrl: '' },
      { url: 'https://ok.example/', ok: true, status: 200, problem: '', finalUrl: '' },
    ]
    const broken = run({ content }, { links: new Map(answers.map((a) => [a.url, a])) }).filter((i) => i.id === 'brokenLink')
    expect(broken.map((b) => [b.quote, b.address, b.text, b.fix])).toEqual([
      ['Old report', 'https://gone.example/a', 'A link does not work: the page is not there.', { kind: 'link', href: 'https://gone.example/a' }],
      ['about us', '/about', 'A link does not work: its site has a problem right now.', { kind: 'link', href: '/about' }],
    ])
    expect(new Set(broken.map((b) => b.key)).size).toBe(2)
  })

  it('suggests SEO fields only where the site’s plugin takes them', () => {
    const profile = { hasCompanion: true, siteUrl: 'https://news.example' }
    expect(run({}, { profile }).find((i) => i.id === 'seo')).toMatchObject({ ok: false, suggestion: true, fix: { kind: 'seo' } })
    expect(run({ meta: { seo: { plugin: 'yoast', title: 'T', description: 'D' } } }, { profile }).find((i) => i.id === 'seo')!.ok).toBe(true)
    expect(run({ meta: { seo: { plugin: 'yoast', title: 'T', description: '' } } }, { profile }).find((i) => i.id === 'seo')!.text).toContain('SEO description')
    expect(run({ meta: { seo: { plugin: 'none', title: '', description: '' } } }, { profile }).find((i) => i.id === 'seo')).toBeUndefined()
    expect(run().find((i) => i.id === 'seo')).toBeUndefined()
  })
})

describe('links in a story', () => {
  it('reads web links once each, resolves site paths and skips mail, phone and anchors', () => {
    const content = p(
      '<a href="https://a.example/x#part">A</a> <a href="https://a.example/x">again</a> <a href="/news/today">local</a> <a href="mailto:desk@news.example">mail</a> <a href="tel:+911234">call</a> <a href="#top">top</a> <a href="https://b.example/"><img src="x" alt="logo"></a>',
    )
    expect(readStory(content, 'https://news.example').links).toEqual([
      { href: 'https://a.example/x#part', url: 'https://a.example/x', text: 'A' },
      { href: '/news/today', url: 'https://news.example/news/today', text: 'local' },
      { href: 'https://b.example/', url: 'https://b.example/', text: 'a picture' },
    ])
  })

  it('checks at most the given number and says how many were left', () => {
    const content = p(Array.from({ length: 53 }, (_, i) => `<a href="https://a.example/${i}">${i}</a>`).join(' '))
    const { urls, skipped } = linksToCheck(content, '', 50)
    expect(urls).toHaveLength(50)
    expect(skipped).toBe(3)
  })

  it('never runs anything while reading the story', () => {
    const content = p('<img src="x" onerror="window.__ran = true" alt=""><script>window.__ran = true</script>')
    readStory(content, '')
    expect((window as { __ran?: boolean }).__ran).toBeUndefined()
  })
})
