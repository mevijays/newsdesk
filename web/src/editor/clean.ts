// HTML from outside, pasted or from the classic editor, made into blocks.

import type { Node as PmNode, Schema } from '@tiptap/pm/model'
import { autop } from './autop'
import { newLocked, readHtmlList, readTable } from './convert'
import { isBlank, isElement, parseHtml, safeHref, tagOf } from './html'
import { isBlockElement, readInline } from './inline'
import { embedNode } from './media'

export interface Converted {
  nodes: PmNode[]
  /** Pictures and other things that could not be taken over. */
  dropped: number
}

/** Pasted HTML: structure, links and simple formatting stay; fonts, colours and the rest go. */
export function pastedHtml(html: string, schema: Schema): Converted {
  const root = parseHtml(html)
  tidy(root)
  return toBlocks(root, schema, false)
}

/** Classic-editor text as blocks, as the WordPress editor converts it. What it cannot convert becomes an HTML block. */
export function classicToBlocks(source: string, schema: Schema): PmNode[] {
  const root = parseHtml(autop(captionsToFigures(source)))
  return toBlocks(root, schema, true).nodes
}

/** Plain text: each line a paragraph; lines that start like a list become a list. WhatsApp's *bold* and _italic_ stay. */
export function pastedText(text: string, schema: Schema): PmNode[] {
  const lines = text.replace(/\r\n?/g, '\n').split('\n').map((l) => l.trim()).filter(Boolean)
  const html = lines.map((line) => {
    const escaped = line.replace(/[&<>]/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;' })[c]!)
    const marked = escaped
      .replace(/(^|\s)\*(\S(?:[^*]*\S)?)\*(?=\s|$|[.,!?])/g, '$1<strong>$2</strong>')
      .replace(/(^|\s)_(\S(?:[^_]*\S)?)_(?=\s|$|[.,!?])/g, '$1<em>$2</em>')
      .replace(/(^|\s)~(\S(?:[^~]*\S)?)~(?=\s|$|[.,!?])/g, '$1<s>$2</s>')
    const bullet = /^[-*•]\s+(.*)$/.exec(marked)
    const number = /^\d+[.)]\s+(.*)$/.exec(marked)
    return bullet ? `<ul><li>${bullet[1]}</li></ul>` : number ? `<ol><li>${number[1]}</li></ol>` : `<p>${marked}</p>`
  })
  // Neighbouring one-item lists of the same kind are one list.
  const joined = html.join('').replace(/<\/(ul|ol)><\1>/g, '')
  return pastedHtml(joined, schema).nodes
}

const TRACKING = /^(utm_\w+|fbclid|gclid|dclid|msclkid|mc_cid|mc_eid|igshid|_ga|_gl)$/i

/** Removes tracking parameters and unwraps Google's redirect links. Returns null for an address that may not be linked. */
export function cleanHref(href: string): string | null {
  const safe = safeHref(href)
  if (!safe || !URL.canParse(safe)) return safe
  let url = new URL(safe)
  const target = url.searchParams.get('q') ?? url.searchParams.get('url')
  if (/(^|\.)google\.[a-z.]+$/i.test(url.hostname) && url.pathname === '/url' && target && URL.canParse(target)) url = new URL(target)
  for (const key of [...url.searchParams.keys()]) if (TRACKING.test(key)) url.searchParams.delete(key)
  return safeHref(url.href)
}

const SEMANTIC: Record<string, string> = { b: 'strong', strong: 'strong', i: 'em', em: 'em', s: 's', del: 's', strike: 's', sub: 'sub', sup: 'sup', code: 'code' }
const DROP = new Set('script style meta link title template noscript head object embed video audio canvas form input button select textarea svg math iframe img picture'.split(' '))

/** Reduces pasted HTML in place to plain elements: no attributes except link addresses, no spans, Word lists as lists. */
function tidy(root: ParentNode) {
  wordLists(root)
  const walk = (parent: ParentNode) => {
    for (const node of [...parent.childNodes]) {
      if (node.nodeType === 8) {
        if (node.nodeValue !== DROPPED) node.remove()
        continue
      }
      if (!isElement(node)) continue
      const tag = tagOf(node)
      const style = node.getAttribute('style') ?? ''
      if (tag === 'iframe' && embedAddress(node)) continue
      if (DROP.has(tag) || tag.includes(':') || /display:\s*none|mso-list:\s*ignore/i.test(style)) {
        node.replaceWith(...(/^(img|picture|video|svg|iframe|object|embed)$/.test(tag) ? [document.createComment(DROPPED)] : []))
        continue
      }
      walk(node)
      if (isBlockElement(node)) {
        for (const a of [...node.attributes]) if (!/^(colspan|rowspan)$/.test(a.name)) node.removeAttribute(a.name)
        if (/^h1$/.test(tag)) node.replaceWith(rename(node, 'h2'))
        continue
      }
      const href = tag === 'a' && node.getAttribute('href') && cleanHref(node.getAttribute('href')!)
      const formats = [SEMANTIC[tag] ?? '', ...stylesOf(style)].filter(Boolean)
      if (tag === 'b' && /font-weight:\s*(normal|400)/i.test(style)) formats.shift()
      const hasBlocks = [...node.querySelectorAll('*')].some(isBlockElement)
      if (tag === 'br') {
        for (const a of [...node.attributes]) node.removeAttribute(a.name)
      } else if (href && !hasBlocks) {
        const link = document.createElement('a')
        link.setAttribute('href', href)
        link.append(...wrapIn(node.childNodes, formats))
        node.replaceWith(link)
      } else {
        node.replaceWith(...(hasBlocks ? [...node.childNodes] : wrapIn(node.childNodes, formats)))
      }
    }
  }
  walk(root)
}

/** Marks a picture or video that was left out, so that it can be counted. */
const DROPPED = 'nd:dropped'

function stylesOf(style: string): string[] {
  const out: string[] = []
  if (/font-weight:\s*(bold|[6-9]00)/i.test(style)) out.push('strong')
  if (/font-style:\s*italic/i.test(style)) out.push('em')
  if (/text-decoration[^;]*line-through/i.test(style)) out.push('s')
  if (/vertical-align:\s*super/i.test(style)) out.push('sup')
  if (/vertical-align:\s*sub/i.test(style)) out.push('sub')
  return out
}

function wrapIn(nodes: NodeListOf<ChildNode>, tags: string[]): Node[] {
  let content: Node[] = [...nodes]
  for (const tag of [...new Set(tags)]) {
    const el = document.createElement(tag)
    el.append(...content)
    content = [el]
  }
  return content
}

function rename(el: Element, tag: string) {
  const out = document.createElement(tag)
  out.append(...el.childNodes)
  return out
}

/** Word writes list items as paragraphs with "mso-list" in their style. */
function wordLists(root: ParentNode) {
  const items = [...root.querySelectorAll('p')].filter((p) => /mso-list:\s*l\d/i.test(p.getAttribute('style') ?? ''))
  let list: Element | null = null
  for (const p of items) {
    const marker = p.querySelector('[style*="mso-list:Ignore" i], [style*="mso-list: Ignore" i]')?.textContent?.trim() ?? ''
    const ordered = /^[\da-z]+[.)]$/i.test(marker)
    const previous = p.previousElementSibling
    if (!list || previous !== list || tagOf(list) !== (ordered ? 'ol' : 'ul')) {
      list = document.createElement(ordered ? 'ol' : 'ul')
      p.before(list)
    }
    const li = document.createElement('li')
    li.append(...p.childNodes)
    list.append(li)
    p.remove()
  }
}

function embedAddress(iframe: Element): string | null {
  const id = /^https:\/\/(www\.)?youtube(-nocookie)?\.com\/embed\/([\w-]{6,})/.exec(iframe.getAttribute('src') ?? '')?.[3]
  return id ? `https://www.youtube.com/watch?v=${id}` : null
}

/** [caption]<img> Text[/caption], the classic editor's captioned image, as a <figure>. */
function captionsToFigures(source: string) {
  return source.replace(/\[caption([^\]]*)\]([^]*?)\[\/caption\]/g, (all, attrs: string, inner: string) => {
    const m = /^\s*((?:<a\b[^>]*>\s*)?<img\b[^>]*>(?:\s*<\/a>)?)([^]*)$/i.exec(inner)
    if (!m) return all
    const align = /align="(align\w+)"/.exec(attrs)?.[1] ?? ''
    return `<figure data-nd-align="${align}">${m[1]}<figcaption>${m[2]!.trim()}</figcaption></figure>`
  })
}

function commentsIn(root: ParentNode): Comment[] {
  const found: Comment[] = []
  const walker = document.createTreeWalker(root, NodeFilter.SHOW_COMMENT)
  for (let n = walker.nextNode(); n; n = walker.nextNode()) if (n.nodeValue === DROPPED) found.push(n as Comment)
  return found
}

function toBlocks(root: ParentNode, schema: Schema, classic: boolean): Converted {
  let dropped = 0
  for (const n of commentsIn(root)) {
    dropped++
    n.remove()
  }
  const nodes: PmNode[] = []
  let inline: Node[] = []

  const flushInline = () => {
    const kept = inline
    inline = []
    if (!kept.every(isBlank)) paragraph(kept)
  }
  const paragraph = (content: Iterable<Node>, el?: Element) => {
    const text = readInline(content, schema)
    if (!text) return locked(el)
    const blank = text.every((n) => (n.isText && !n.text!.trim()) || n.type.name === 'hardBreak')
    if (blank) return
    const align = el && /text-align:\s*(left|center|right)/i.exec(el.getAttribute('style') ?? '')?.[1]
    const wp = align ? { json: `{"align":"${align}"}`, root: { class: `has-text-align-${align}` } } : null
    nodes.push(schema.nodes.paragraph!.create({ wp }, text))
  }
  /** In the classic editor: kept as an HTML block. When pasting: left out. */
  const locked = (el?: Element | ChildNode) => {
    if (!el) return
    if (classic) nodes.push(newLocked(schema, 'html', isElement(el) ? el.outerHTML : el.textContent!))
    else dropped++
  }

  const walk = (parent: ParentNode) => {
    for (const node of [...parent.childNodes]) {
      if (node.nodeType === 8 && /^more\b/.test(node.nodeValue!.trim()) && classic) {
        flushInline()
        nodes.push(schema.nodes.more!.create())
        continue
      }
      if (isElement(node) && tagOf(node) === 'iframe') {
        flushInline()
        const embed = embedAddress(node) && embedNode(schema, embedAddress(node)!)
        if (embed) nodes.push(embed)
        else locked(node)
        continue
      }
      if (classic && isElement(node) && tagOf(node) === 'p' && /^\s*\[[\w-]+[^\]]*\]\s*$/.test(node.textContent!) && !node.children.length) {
        flushInline()
        nodes.push(newLocked(schema, 'shortcode', node.textContent!.trim()))
        continue
      }
      if (!isBlockElement(node)) {
        if (classic && /^\s*\[[\w-]+[^\]]*\]\s*$/.test(node.textContent ?? '') && node.nodeType === 3 && !inline.length) {
          nodes.push(newLocked(schema, 'shortcode', node.textContent!.trim()))
          continue
        }
        if (classic && isElement(node) && tagOf(node) === 'img') {
          flushInline()
          nodes.push(classicImage(node, null, schema) ?? newLocked(schema, 'html', node.outerHTML))
          continue
        }
        inline.push(node)
        continue
      }
      flushInline()
      const el = node as Element
      const tag = tagOf(el)
      if (tag === 'p') {
        const only = [...el.childNodes].filter((n) => !isBlank(n))
        const img = only.length === 1 && isElement(only[0]!) && tagOf(only[0]) === 'img' ? only[0] : null
        if (only.length === 1 && only[0]!.nodeType === 8) walk(el)
        else if (classic && img) nodes.push(classicImage(img, null, schema) ?? newLocked(schema, 'html', el.outerHTML))
        else paragraph(el.childNodes, el)
      } else if (/^h[1-6]$/.test(tag)) {
        const text = readInline(el.childNodes, schema)
        if (text?.length) nodes.push(schema.nodes.heading!.create({ level: Math.max(2, Number(tag[1])) }, text))
        else if (!text) locked(el)
      } else if (tag === 'ul' || tag === 'ol') {
        unwrapParagraphs(el)
        const list = readHtmlList(el, schema, null)
        if (list) nodes.push(list)
        else locked(el)
      } else if (tag === 'blockquote') {
        const inner = toBlocks(el, schema, classic)
        dropped += inner.dropped
        const quotable = inner.nodes.filter((n) => n.type.spec.group?.includes('quotable'))
        if (quotable.length) nodes.push(schema.nodes.quote!.create(null, [...quotable, schema.nodes.caption!.create()]))
      } else if (tag === 'pre') {
        const code = el.children.length === 1 && tagOf(el.children[0]!) === 'code'
        const text = el.textContent!.replace(/\r\n?/g, '\n').replace(/^\n/, '')
        if (text.trim()) nodes.push(schema.nodes.preformatted!.create({ kind: code ? 'code' : 'preformatted' }, schema.text(text)))
      } else if (tag === 'hr') {
        nodes.push(schema.nodes.separator!.create())
      } else if (tag === 'table') {
        for (const cell of el.querySelectorAll('td, th')) unwrapParagraphs(cell)
        if (!classic) for (const part of el.querySelectorAll('thead, tbody, tfoot')) [...part.attributes].forEach((a) => part.removeAttribute(a.name))
        const grid = readTable(tableWithSections(el), schema)
        if (grid) nodes.push(schema.nodes.tableBlock!.create(null, [grid, schema.nodes.caption!.create()]))
        else if (classic) locked(el)
        else walk(el)
      } else if (tag === 'figure' && classic) {
        const img = el.querySelector('img')
        const caption = el.querySelector('figcaption')
        nodes.push((img && classicImage(img, caption, schema, el.getAttribute('data-nd-align'))) || newLocked(schema, 'html', el.outerHTML))
      } else if (classic && el.attributes.length) {
        locked(el)
      } else {
        walk(el)
      }
    }
  }
  walk(root)
  flushInline()
  return { nodes, dropped }
}

/** Paragraphs inside a list item or table cell become line breaks. */
function unwrapParagraphs(container: Element) {
  for (const p of container.querySelectorAll(':scope > p, li > p')) {
    if (p.nextElementSibling && tagOf(p.nextElementSibling) === 'p') p.after(document.createElement('br'))
    p.replaceWith(...p.childNodes)
  }
}

/** A table without a head gets one if its first row has only <th> cells, as web pages often write it. */
function tableWithSections(table: Element): Element {
  const first = table.querySelector(':scope > tbody > tr, :scope > tr')
  if (table.querySelector(':scope > thead') || !first || ![...first.children].every((c) => tagOf(c) === 'th')) return table
  const thead = document.createElement('thead')
  table.prepend(thead)
  thead.append(first)
  return table
}

/** An <img> of the classic editor, with its alignment, size and attachment ID, as an image block. */
function classicImage(img: Element, caption: Element | null, schema: Schema, figureAlign?: string | null): PmNode | null {
  const src = img.getAttribute('src')?.trim()
  if (!src || (/^[a-z][\w+.-]*:/i.test(src) && !/^(https?|newsdesk-media):/i.test(src))) return null
  const cls = img.getAttribute('class') ?? ''
  const id = Number(/wp-image-(\d+)/.exec(cls)?.[1]) || undefined
  const size = /size-(\w+)/.exec(cls)?.[1]
  const align = /align(left|right|center)/.exec(figureAlign || cls)?.[1]
  const content = caption ? readInline(caption.childNodes, schema) : []
  if (!content) return null
  const json = JSON.stringify({ ...(id && { id }), ...(size && { sizeSlug: size }), ...(align && { align }), linkDestination: 'none' })
  const root = { class: ['wp-block-image', align && `align${align}`, size && `size-${size}`].filter(Boolean).join(' ') }
  const parts = { img: { src, alt: img.getAttribute('alt') ?? '', ...(id && { class: `wp-image-${id}` }) } }
  return schema.nodes.image!.create({ wp: { json: json.replace(/</g, '\\u003c'), root, parts } }, content)
}
