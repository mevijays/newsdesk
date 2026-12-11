// Safe HTML of a story for previews and comparisons.

import DOMPurify from 'dompurify'
import { autop } from './autop'
import { isBlock, parseJson, scanBlocks, type Piece } from './blocks'
import { escapeAttr, escapeText, isWebAddress, parseHtml } from './html'
import { providerName } from './media'

const KEPT_CLASS = /^(wp-|has-|is-|align|size-|columns-|blocks-gallery)/
const KEPT_STYLE = ['color', 'background-color', 'text-align', 'width', 'height', 'font-weight', 'font-style', 'text-decoration']
const FRAMES = new Set(['iframe', 'frame', 'object', 'embed', 'video', 'audio'])

const purifier = DOMPurify(window)
let imageUrl: (src: string) => string = (src) => src

purifier.addHook('uponSanitizeElement', (node, data) => {
  // Frames from other sites cannot be shown; a link says what was there.
  if (!FRAMES.has(data.tagName) || !(node instanceof Element)) return
  const src = node.getAttribute('src') ?? node.getAttribute('data') ?? node.querySelector('source')?.getAttribute('src') ?? ''
  node.replaceWith(isWebAddress(src) ? parseHtml(embedCard('Embedded content', src)) : '')
})

/** Addresses of pictures, mapped before the sanitiser drops the ones it does not know, such as newsdesk-media:. */
const imageSources = new WeakMap<Element, string>()
purifier.addHook('beforeSanitizeAttributes', (node) => {
  if (node.nodeName === 'IMG') imageSources.set(node as Element, imageUrl((node as Element).getAttribute('src') ?? ''))
})

purifier.addHook('afterSanitizeAttributes', (node) => {
  const cls = node.getAttribute('class')
  if (cls !== null) {
    const kept = cls.split(/\s+/).filter((c) => KEPT_CLASS.test(c))
    if (kept.length) node.setAttribute('class', kept.join(' '))
    else node.removeAttribute('class')
  }
  const style = node.getAttribute('style')
  if (style !== null) {
    const shown = KEPT_STYLE.map((p) => [p, (node as HTMLElement).style.getPropertyValue(p)]).filter(([, v]) => v && !/url\(/i.test(v))
    if (shown.length) node.setAttribute('style', shown.map(([p, v]) => `${p}:${v}`).join(';'))
    else node.removeAttribute('style')
  }
  node.removeAttribute('id')
  if (node.tagName === 'A' && node.hasAttribute('href')) {
    node.setAttribute('target', '_blank')
    node.setAttribute('rel', 'noopener noreferrer')
  }
  if (node.tagName === 'IMG') {
    const src = imageSources.get(node) ?? ''
    if (/^(https:|data:image\/|blob:|\/(?!\/))/i.test(src)) node.setAttribute('src', src)
    else node.removeAttribute('src')
    node.removeAttribute('srcset')
    node.removeAttribute('sizes')
    node.setAttribute('loading', 'lazy')
    node.setAttribute('referrerpolicy', 'no-referrer')
  }
})

const CONFIG = {
  USE_PROFILES: { html: true },
  FORBID_TAGS: ['style', 'form', 'input', 'button', 'textarea', 'select', 'option', 'source', 'track', 'link', 'meta', 'base', 'dialog'],
  FORBID_ATTR: ['srcset', 'action', 'formaction', 'name'],
  ALLOW_DATA_ATTR: false,
}

/** A link in place of an embed. The caption is untrusted HTML: it is only ever sanitised, never put into the page. */
const embedCard = (label: string, url: string, caption = '') =>
  `<figure class="wp-block-embed nd-embed-card"><p><a href="${escapeAttr(url)}">${escapeText(label)}: ${escapeText(url)}</a></p>${caption}</figure>`

/** The block markup without its comments, embeds as labelled links. Classic text gets its paragraphs. */
function shownHtml(pieces: Piece[]): string {
  return pieces
    .map((piece) => {
      if (!isBlock(piece)) return piece.source
      if (/^(core-)?embed/.test(piece.name)) {
        const json = parseJson(piece.json) ?? {}
        const url = typeof json.url === 'string' ? json.url : ''
        const caption = /<figcaption[^]*<\/figcaption>/.exec(piece.inner)?.[0] ?? ''
        if (url) return embedCard(providerName(json.providerNameSlug), url, caption)
      }
      return shownHtml(piece.children)
    })
    .join('')
}

/** Safe HTML of a story: no scripts, event handlers, forms or frames. */
export function renderStory(content: string, toImageUrl: (src: string) => string): string {
  const html = content.includes('<!-- wp:') ? shownHtml(scanBlocks(content)) : autop(content)
  imageUrl = toImageUrl
  try {
    return purifier.sanitize(html, CONFIG)
  } finally {
    imageUrl = (src) => src
  }
}
