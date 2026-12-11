// The story as block markup, to and from the editor document.
//
// The rule that everything here serves: what the user did not change is written back exactly as it was read.
// Each block node remembers its Origin, the text it was made from. If the node still equals the node that was
// made from that text, the text is written. This holds for nested blocks and after an undo too.

import type { Node as PmNode, Schema } from '@tiptap/pm/model'
import { TableMap } from '@tiptap/pm/tables'
import { autop } from './autop'
import { isBlock, parseJson, scanBlocks, wrapBlock, writeJson, type Block, type Piece } from './blocks'
import { escapeText, isBlank, isElement, openTag, parseHtml, readAttrs, tagOf, withClasses, type HtmlAttrs } from './html'
import { isBlockElement, readInline, readRuns, runsKey, writeInline } from './inline'

let originCount = 0

export class Origin {
  /** The only property ProseMirror sees when it compares two nodes. The others would lead it in circles. */
  readonly id = ++originCount
  readonly #source: string
  readonly #previous: Origin | null
  readonly #gap: string
  #node: PmNode | null = null

  constructor(source: string, previous: Origin | null = null, gap = '') {
    this.#source = source
    this.#previous = previous
    this.#gap = gap
  }
  get source() {
    return this.#source
  }
  setNode(node: PmNode) {
    this.#node = node
    return node
  }
  isOf(node: PmNode) {
    return this.#node === node || !!this.#node?.eq(node)
  }
  /** The white space between two blocks, if they were neighbours in the text. */
  gapAfter(other: Origin | null) {
    return other && other === this.#previous ? this.#gap : null
  }
}

/** The parts of a block that are not its text: attributes of the comment and of the elements. */
export interface Wp {
  json: string
  root: HtmlAttrs
  /** By element: "img", "a", "caption", "table" and so on. */
  parts?: Partial<Record<string, HtmlAttrs>>
}

export const wpOf = (node: PmNode) => node.attrs.wp as Wp | null
const originOf = (node: PmNode) => (node.attrs.origin ?? null) as Origin | null

export const jsonOf = (node: PmNode) => parseJson(wpOf(node)?.json ?? '') ?? {}

export interface Story {
  doc: PmNode
  lead: string
  trail: string
  /** The content, if there is no block and no text in it. */
  blank: string
}

/* Reading */

interface Read {
  type: string
  attrs?: Record<string, unknown>
  wp?: Wp
  content?: PmNode[]
}

/** A block being read: its HTML, with a comment "nd:0" in the place of each block inside it. */
interface Reading {
  block: Block
  json: Record<string, unknown>
  root: Element
  schema: Schema
  inner: Block[]
}

const SLOT = /^nd:(\d+)$/

const visible = (parent: Node) => [...parent.childNodes].filter((n) => !isBlank(n))
const elementsOf = (parent: Node) => {
  const nodes = visible(parent)
  return nodes.every(isElement) ? (nodes as Element[]) : null
}
/** The child elements, if their tags are exactly these. A tag ending in "?" may be missing. */
function childrenByTag<T extends string>(parent: Node, ...expected: T[]): (Element | null)[] | null {
  const found = elementsOf(parent)
  if (!found) return null
  const out = expected.map((tag) => {
    const optional = tag.endsWith('?')
    const ok = found[0] && tagOf(found[0]) === tag.replace('?', '')
    return ok ? found.shift()! : optional ? null : undefined
  })
  return found.length || out.includes(undefined) ? null : (out as (Element | null)[])
}

const captionNode = (schema: Schema, el: Element | null, keepSpace = false) => {
  const content = el ? readInline(el.childNodes, schema, keepSpace) : []
  return content && schema.nodes.caption!.create(null, content)
}

/** Reads the blocks in these nodes, all of which must be slots or blank, as editable nodes of the given types. */
function readSlots({ inner, schema, block }: Reading, nodes: Node[], types: string[]): PmNode[] | null {
  const blocks = nodes.map((n) => inner[Number(SLOT.exec(n.nodeValue ?? '')?.[1] ?? -1)])
  if (!blocks.length) return []
  if (blocks.includes(undefined)) return null
  // With the white space between them, which only holds blank text here.
  const pieces = block.children.slice(block.children.indexOf(blocks[0]!), block.children.indexOf(blocks.at(-1)!) + 1)
  const read = readPieces(pieces, schema)
  return read.every((n) => types.includes(n.type.name)) ? read : null
}

const LISTS = ['bulletList', 'orderedList']
const QUOTABLE = ['paragraph', 'heading', ...LISTS]

/** <ul> and <ol> without block comments inside, as WordPress wrote them before 6.1. */
export function readHtmlList(list: Element, schema: Schema, wp: Wp | null): PmNode | null {
  const items = elementsOf(list)?.map((li) => {
    if (tagOf(li) !== 'li') return null
    const nodes = visible(li)
    const at = nodes.findIndex((n) => isElement(n) && /^[uo]l$/.test(tagOf(n)))
    const rest = at < 0 ? [] : nodes.slice(at)
    const text = readInline(at < 0 ? li.childNodes : nodes.slice(0, at), schema)
    const inner = rest.map((n) => (isElement(n) && /^[uo]l$/.test(tagOf(n)) ? readHtmlList(n, schema, null) : null))
    if (!text || inner.includes(null)) return null
    const root = readAttrs(li)
    return schema.nodes.listItem!.create({ wp: Object.keys(root).length ? { json: '', root } : null }, [
      schema.nodes.paragraph!.create(null, text),
      ...(inner as PmNode[]),
    ])
  })
  if (!items?.length || items.includes(null)) return null
  const ordered = tagOf(list) === 'ol'
  return schema.nodes[ordered ? 'orderedList' : 'bulletList']!.create({ wp: wp ?? newListWp(readAttrs(list), ordered) }, items as PmNode[])
}

function newListWp(root: HtmlAttrs, ordered: boolean): Wp {
  const start = Number(root.start)
  return {
    json: writeJson({ ...(ordered && { ordered }), ...(ordered && root.start && start ? { start } : {}) }),
    root: { ...(ordered && root.start && start ? { start: String(start) } : {}), class: 'wp-block-list' },
  }
}

const readers: Partial<Record<string, (r: Reading) => Read | null>> = {
  paragraph: ({ root, schema, block }) => {
    const content = tagOf(root) === 'p' && readInline(root.childNodes, schema)
    return content ? { type: 'paragraph', wp: { json: block.json, root: readAttrs(root) }, content } : null
  },
  heading: ({ root, schema, block, json }) => {
    const level = Number(/^h([1-6])$/.exec(tagOf(root))?.[1])
    const content = level === (json.level ?? 2) && readInline(root.childNodes, schema)
    return content ? { type: 'heading', attrs: { level }, wp: { json: block.json, root: readAttrs(root) }, content } : null
  },
  list: (r) => {
    const { root, block, schema, json } = r
    const ordered = tagOf(root) === 'ol'
    if (!/^[uo]l$/.test(tagOf(root)) || ordered !== !!json.ordered) return null
    const wp = { json: block.json, root: readAttrs(root) }
    if (!r.inner.length) {
      const list = readHtmlList(root, schema, { ...wp, root: withClasses(wp.root, ['wp-block-list'], () => false) })
      return list && { type: list.type.name, wp: wpOf(list)!, content: [...list.children] }
    }
    const content = readSlots(r, visible(root), ['listItem'])
    return content?.length ? { type: ordered ? 'orderedList' : 'bulletList', wp, content } : null
  },
  'list-item': (r) => {
    const nodes = [...r.root.childNodes]
    const at = nodes.findIndex((n) => n.nodeType === 8 && SLOT.test(n.nodeValue!))
    const text = readInline(at < 0 ? nodes : nodes.slice(0, at), r.schema)
    const lists = at < 0 ? [] : readSlots(r, nodes.slice(at).filter((n) => !isBlank(n)), LISTS)
    if (tagOf(r.root) !== 'li' || !text || !lists) return null
    const content = [r.schema.nodes.paragraph!.create(null, text), ...lists]
    return { type: 'listItem', wp: { json: r.block.json, root: readAttrs(r.root) }, content }
  },
  quote: (r) => {
    const { root, schema, block } = r
    const nodes = visible(root)
    const last = nodes.at(-1)
    const cite = last && isElement(last) && tagOf(last) === 'cite' ? last : null
    const body = cite ? nodes.slice(0, -1) : nodes
    // Before WordPress 6.0 a quote held plain <p> elements.
    const old = body.map((n) => {
      const text = isElement(n) && tagOf(n) === 'p' && !n.attributes.length && readInline(n.childNodes, schema)
      return text ? schema.nodes.paragraph!.create(null, text) : null
    })
    const blocks = r.inner.length ? readSlots(r, body, QUOTABLE) : old.includes(null) ? null : (old as PmNode[])
    const caption = captionNode(schema, cite)
    if (tagOf(root) !== 'blockquote' || !blocks?.length || !caption) return null
    return { type: 'quote', wp: { json: block.json, root: readAttrs(root), parts: partsOf({ caption: cite }) }, content: [...blocks, caption] }
  },
  pullquote: ({ root, schema, block }) => {
    const quote = tagOf(root) === 'figure' && childrenByTag(root, 'blockquote')?.[0]
    const [p, cite] = (quote && childrenByTag(quote, 'p', 'cite?')) || []
    const text = p && readInline(p.childNodes, schema)
    const caption = captionNode(schema, cite ?? null)
    if (!quote || !text || !caption) return null
    return {
      type: 'pullquote',
      wp: { json: block.json, root: readAttrs(root), parts: partsOf({ blockquote: quote, p, caption: cite! }) },
      content: [schema.nodes.paragraph!.create(null, text), caption],
    }
  },
  image: ({ root, schema, block }) => {
    // Before WordPress 6.0 an aligned image had a <div> around its figure.
    const wrap = tagOf(root) === 'div' ? root : null
    const figure = wrap ? childrenByTag(wrap, 'figure')?.[0] : root
    if (!figure || tagOf(figure) !== 'figure') return null
    const linked = childrenByTag(figure, 'a', 'figcaption?')
    const [first, caption] = linked ?? childrenByTag(figure, 'img', 'figcaption?') ?? []
    const img = linked ? childrenByTag(first!, 'img')?.[0] : first
    const content = img && (caption ? readInline(caption.childNodes, schema) : [])
    if (!content) return null
    const parts = partsOf({ wrap, a: linked ? first! : null, img, caption: caption ?? null })
    return { type: 'image', wp: { json: block.json, root: readAttrs(figure), parts }, content }
  },
  gallery: (r) => {
    const nodes = visible(r.root)
    const last = nodes.at(-1)
    const figcaption = last && isElement(last) && tagOf(last) === 'figcaption' ? last : null
    const images = r.inner.length ? readSlots(r, figcaption ? nodes.slice(0, -1) : nodes, ['image']) : null
    const caption = captionNode(r.schema, figcaption)
    if (tagOf(r.root) !== 'figure' || !images || !caption) return null
    const wp = { json: r.block.json, root: readAttrs(r.root), parts: partsOf({ caption: figcaption }) }
    return { type: 'gallery', wp, content: [...images, caption] }
  },
  table: ({ root, schema, block }) => {
    const [table, figcaption] = (tagOf(root) === 'figure' && childrenByTag(root, 'table', 'figcaption?')) || []
    const grid = table && readTable(table, schema)
    const caption = captionNode(schema, figcaption ?? null)
    if (!grid || !caption) return null
    const wp = { json: block.json, root: readAttrs(root), parts: partsOf({ table, caption: figcaption! }) }
    return { type: 'tableBlock', wp, content: [grid, caption] }
  },
  embed: ({ root, schema, block, json }) => {
    const [wrapper, figcaption] = (tagOf(root) === 'figure' && childrenByTag(root, 'div', 'figcaption?')) || []
    const content = figcaption ? readInline(figcaption.childNodes, schema) : []
    if (!wrapper || wrapper.children.length || !json.url || wrapper.textContent!.trim() !== json.url || !content) return null
    const parts = partsOf({ wrapper, caption: figcaption! })
    return { type: 'embed', wp: { json: block.json, root: readAttrs(root), parts }, content }
  },
  separator: ({ root }) => (tagOf(root) === 'hr' ? { type: 'separator' } : null),
  code: ({ root, schema, block }) => {
    const code = tagOf(root) === 'pre' && root.childNodes.length === 1 && childrenByTag(root, 'code')?.[0]
    const content = code && readInline(code.childNodes, schema, true)
    if (!content) return null
    return { type: 'preformatted', attrs: { kind: 'code' }, wp: { json: block.json, root: readAttrs(root), parts: partsOf({ code }) }, content }
  },
  preformatted: (r) => readPre(r, 'preformatted'),
  verse: (r) => readPre(r, 'verse'),
}

function readPre({ root, schema, block }: Reading, kind: string): Read | null {
  const content = tagOf(root) === 'pre' && readInline(root.childNodes, schema, true)
  return content ? { type: 'preformatted', attrs: { kind }, wp: { json: block.json, root: readAttrs(root) }, content } : null
}

const partsOf = (elements: Record<string, Element | null | undefined>) =>
  Object.fromEntries(Object.entries(elements).flatMap(([key, el]) => (el ? [[key, readAttrs(el)]] : [])))

/** The rows of a <table>, or null if it has more than rows and cells, or rows of different lengths. */
export function readTable(table: Element, schema: Schema): PmNode | null {
  const rows: PmNode[] = []
  for (const part of elementsOf(table) ?? []) {
    const section = { thead: 'head', tbody: 'body', tfoot: 'foot' }[tagOf(part)]
    if (!section || part.attributes.length) return null
    for (const tr of elementsOf(part) ?? []) {
      const cells = elementsOf(tr)?.map((cell) => {
        const content = /^t[dh]$/.test(tagOf(cell)) && readInline(cell.childNodes, schema)
        const { colspan, rowspan, ...html } = readAttrs(cell)
        const attrs = { colspan: Number(colspan ?? 1), rowspan: Number(rowspan ?? 1), html }
        return content ? schema.nodes[tagOf(cell) === 'th' ? 'tableHeader' : 'tableCell']!.create(attrs, content) : null
      })
      if (tagOf(tr) !== 'tr' || tr.attributes.length || !cells?.length || cells.includes(null)) return null
      rows.push(schema.nodes.tableRow!.create({ section }, cells as PmNode[]))
    }
  }
  const node = rows.length ? schema.nodes.table!.create(null, rows) : null
  return node && !TableMap.get(node).problems ? node : null
}

/** Makes a node for a block that can be edited without losing anything, or null. */
function readEditable(block: Block, schema: Schema): (Read & { wp?: Wp }) | null {
  if (block.name === 'more') return /^\s*<!--more/.test(block.inner) && !block.broken ? { type: 'more' } : null
  const read = readers[block.name]
  const json = parseJson(block.json)
  if (!read || !json || block.broken || block.selfClosing) return null
  const inner: Block[] = []
  const html = block.children.map((p) => (isBlock(p) ? `<!--nd:${inner.push(p) - 1}-->` : p.source)).join('')
  const [root, ...others] = visible(parseHtml(html))
  return root && isElement(root) && !others.length ? read({ block, json, root, schema, inner }) : null
}

/** Compares two pieces of HTML by what they mean. */
function meaning(html: string): string {
  const key = (parent: Node, keepSpace: boolean): string => {
    let out = ''
    let inline: Node[] = []
    const flush = () => {
      const runs = readRuns(inline, keepSpace)
      out += runs ? runsKey(runs) : '?'
      inline = []
    }
    for (const node of parent.childNodes) {
      if (!isBlockElement(node)) {
        inline.push(node)
        continue
      }
      if (keepSpace || !inline.every(isBlank)) flush()
      inline = []
      const el = node as Element
      const attrs = readAttrs(el)
      const classes = [...new Set(attrs.class?.split(/\s+/))].filter(Boolean).sort()
      const sorted = Object.entries(withClasses(attrs, classes, () => true)).sort(([a], [b]) => (a < b ? -1 : 1))
      out += `${openTag(tagOf(el), Object.fromEntries(sorted))}${key(el, keepSpace || tagOf(el) === 'pre')}</>`
    }
    if (inline.length && (keepSpace || !inline.every(isBlank))) flush()
    return out
  }
  return key(parseHtml(html.replace(/-->[ \t\n\r\f]+</g, '--><').replace(/>[ \t\n\r\f]+<!--/g, '><!--')), false)
}

const MARKERS = /<!--\s+\/?wp:(list|list-item|paragraph)\s[^>]*-->/g

/** True if writing the node anew gives the same block. Old lists and quotes may gain the comments they lacked. */
function survives(node: PmNode, block: Block): boolean {
  const written = renderBlock(node)
  if (written === block.source) return true
  const again = scanBlocks(written)[0]
  if (!again || !isBlock(again) || again.json !== block.json) return false
  if (block.children.some(isBlock) || !/^(list|quote)$/.test(block.name)) return meaning(again.inner) === meaning(block.inner)
  const old = (html: string) => meaning(html.replace(MARKERS, '')).replaceAll(' class="wp-block-list"', '')
  return old(again.inner) === old(withoutListClass(block.inner))
}
const withoutListClass = (html: string) => html.replace(/ class="wp-block-list"/g, '')

function readBlock(block: Block, schema: Schema, origin: Origin): PmNode {
  const read = readEditable(block, schema)
  if (read) {
    const attrs = { ...read.attrs, origin, wp: read.wp ?? null }
    const node = schema.nodes[read.type]!.create(attrs, read.content)
    if (node.isAtom && !read.wp ? true : survives(node, block)) return origin.setNode(node)
  }
  return origin.setNode(schema.nodes.locked!.create({ origin, name: block.name }))
}

const isBlankText = (text: string) => !/[^ \t\n\r\f]/.test(text)

function readPieces(pieces: Piece[], schema: Schema, classic = false, done?: (gap: string) => void): PmNode[] {
  const nodes: PmNode[] = []
  let gap = ''
  let previous: Origin | null = null
  for (const piece of pieces) {
    if (isBlock(piece)) {
      previous = new Origin(piece.source, previous, gap)
      gap = ''
      nodes.push(readBlock(piece, schema, previous))
    } else if (isBlankText(piece.source)) {
      gap += piece.source
    } else {
      const [, before, html, after] = /^([ \t\n\r\f]*)([^]*?)([ \t\n\r\f]*)$/.exec(piece.source)!
      previous = new Origin(html!, previous, gap + before)
      gap = after!
      nodes.push(previous.setNode(schema.nodes.locked!.create({ origin: previous, name: '', classic })))
    }
  }
  done?.(gap)
  return nodes
}

export function parseStory(content: string, schema: Schema): Story {
  const pieces = scanBlocks(content)
  let trail = ''
  const nodes = readPieces(pieces, schema, !content.includes('<!-- wp:'), (gap) => (trail = gap))
  if (!nodes.length) return { doc: schema.node('doc', null, [schema.node('paragraph')]), lead: '', trail: '', blank: content }
  const lead = /^[ \t\n\r\f]*/.exec(content)![0]
  return { doc: schema.node('doc', null, nodes), lead, trail, blank: '' }
}

/** Makes a locked block from markup that was not in the story before. */
export function newLocked(schema: Schema, name: string, inner: string): PmNode {
  const origin = new Origin(wrapBlock(name, '', inner))
  return origin.setNode(schema.nodes.locked!.create({ origin, name }))
}

/* Writing */

export function writeStory({ doc }: Pick<Story, 'doc'>, { lead, trail, blank }: Omit<Story, 'doc'>): string {
  const nodes = [...doc.children]
  // Next to blocks WordPress no longer adds paragraphs to classic text, so they have to be in it.
  const mixed = nodes.some((n) => n.type.name !== 'locked' || !n.attrs.classic) && writeBlocks(nodes.filter((n) => !n.attrs.classic)) !== ''
  const body = writeBlocks(nodes, mixed)
  return body ? lead + body + trail : blank
}

function writeBlocks(nodes: readonly PmNode[], mixed = false): string {
  let out = ''
  let before: PmNode | null = null
  for (const node of nodes) {
    const source = mixed && node.attrs.classic ? autop(originOf(node)!.source) : writeBlock(node)
    if (!source) continue
    if (before) out += originOf(node)?.gapAfter(originOf(before)) ?? '\n\n'
    out += source
    before = node
  }
  return out
}

/** The markup of one block. Empty for text blocks the user left empty. */
export function writeBlock(node: PmNode): string {
  const origin = originOf(node)
  if (origin?.isOf(node) || node.type.name === 'locked') return origin!.source
  return isEmptyText(node) ? '' : renderBlock(node)
}

const TEXT_BLOCKS = new Set(['paragraph', 'heading', 'listItem', 'quote', 'pullquote', 'preformatted', ...LISTS])

function isEmptyText(node: PmNode): boolean {
  if (!TEXT_BLOCKS.has(node.type.name) || node.textContent.trim()) return false
  let found = false
  node.descendants((n) => void (found ||= n.type.name === 'rawInline'))
  return !found
}

/** Changes the JSON text only if a value differs, so that it normally stays as it was written. */
export function editJson(json: string, changes: Record<string, unknown>): string {
  const attrs = parseJson(json) ?? {}
  const entries = Object.entries(changes).filter(([key, value]) => JSON.stringify(attrs[key]) !== JSON.stringify(value))
  if (!entries.length) return json
  for (const [key, value] of entries) {
    if (value === undefined) delete attrs[key]
    else attrs[key] = value
  }
  return writeJson(attrs)
}

const CAPTION = { class: 'wp-element-caption' }
const element = (tag: string, attrs: HtmlAttrs | undefined, inner: string) => `${openTag(tag, attrs ?? null)}${inner}</${tag}>`

/** The caption or source line at the end of a block, or nothing if it is empty. */
function writeCaption(tag: string, node: PmNode, wp: Wp | null, standard?: HtmlAttrs) {
  const text = writeInline(node.content)
  return text && element(tag, wp?.parts?.caption ?? standard, text)
}

/** Text that WordPress would take for a shortcode or an embed is written in a form it leaves alone. */
const escapeCode = (text: string) =>
  escapeText(text)
    .replace(/\[/g, '&#91;')
    .replace(/^(\s*https?:)\/\/([^\s<>"]+\s*)$/gm, '$1&#47;&#47;$2')

const writers: Record<string, (node: PmNode, wp: Wp | null) => string> = {
  paragraph: (node, wp) => wrapBlock('paragraph', wp?.json ?? '', element('p', wp?.root, writeInline(node.content))),
  heading: (node, wp) => {
    const level = node.attrs.level as number
    const json = editJson(wp?.json ?? '', { level: level === 2 && !jsonOf(node).level ? undefined : level })
    return wrapBlock('heading', json, element(`h${level}`, wp?.root ?? { class: 'wp-block-heading' }, writeInline(node.content)))
  },
  bulletList: (node, wp) => writeList(node, wp, false),
  orderedList: (node, wp) => writeList(node, wp, true),
  listItem: (node, wp) => {
    const [text, ...lists] = node.children
    return wrapBlock('list-item', wp?.json ?? '', element('li', wp?.root, writeInline(text!.content) + writeBlocks(lists)))
  },
  quote: (node, wp) => {
    const blocks = writeBlocks(node.children.slice(0, -1))
    const cite = writeCaption('cite', node.lastChild!, wp)
    return wrapBlock('quote', wp?.json ?? '', element('blockquote', wp?.root ?? { class: 'wp-block-quote' }, blocks + cite))
  },
  pullquote: (node, wp) => {
    const text = element('p', wp?.parts?.p, writeInline(node.firstChild!.content))
    const quote = element('blockquote', wp?.parts?.blockquote, text + writeCaption('cite', node.lastChild!, wp))
    return wrapBlock('pullquote', wp?.json ?? '', element('figure', wp?.root ?? { class: 'wp-block-pullquote' }, quote))
  },
  image: (node, wp) => {
    const { img, a, wrap } = wp?.parts ?? {}
    const picture = openTag('img', img ?? null).replace(/>$/, '/>')
    const figure = element('figure', wp?.root, (a ? element('a', a, picture) : picture) + writeCaption('figcaption', node, wp, CAPTION))
    return wrapBlock('image', wp?.json ?? '', wrap ? element('div', wrap, figure) : figure)
  },
  gallery: (node, wp) => {
    const caption = writeCaption('figcaption', node.lastChild!, wp, { class: 'blocks-gallery-caption wp-element-caption' })
    const root = wp?.root ?? { class: 'wp-block-gallery has-nested-images columns-default is-cropped' }
    return wrapBlock('gallery', wp?.json ?? '{"linkTo":"none"}', element('figure', root, writeBlocks(node.children.slice(0, -1)) + caption))
  },
  tableBlock: (node, wp) => {
    const [table, caption] = node.children as [PmNode, PmNode]
    const sections = ['head', 'body', 'foot'].map((section) => {
      const rows = table.children.filter((row) => row.attrs.section === section)
      return rows.length ? element(`t${section}`, undefined, rows.map(writeRow).join('')) : ''
    })
    const grid = element('table', wp?.parts?.table ?? { class: 'has-fixed-layout' }, sections.join(''))
    const figure = element('figure', wp?.root ?? { class: 'wp-block-table' }, grid + writeCaption('figcaption', caption, wp, CAPTION))
    return wrapBlock('table', wp?.json ?? '', figure)
  },
  embed: (node, wp) => {
    const wrapper = element('div', wp?.parts?.wrapper ?? { class: 'wp-block-embed__wrapper' }, `\n${escapeText(String(jsonOf(node).url))}\n`)
    return wrapBlock('embed', wp!.json, element('figure', wp!.root, wrapper + writeCaption('figcaption', node, wp, CAPTION)))
  },
  separator: () => wrapBlock('separator', '', '<hr class="wp-block-separator has-alpha-channel-opacity"/>'),
  more: () => wrapBlock('more', '', '<!--more-->'),
  preformatted: (node, wp) => {
    const kind = node.attrs.kind as string
    const root = wp?.root ?? { class: `wp-block-${kind}` }
    const text = writeInline(node.content, kind === 'code' ? escapeCode : escapeText)
    // A browser ignores a line break straight after <pre>.
    const inner = kind === 'code' ? element('code', wp?.parts?.code, text) : text.replace(/^\n/, '\n\n')
    return wrapBlock(kind, wp?.json ?? '', element('pre', root, inner))
  },
}

const renderBlock = (node: PmNode) => writers[node.type.name]!(node, wpOf(node))

function writeList(node: PmNode, wp: Wp | null, ordered: boolean) {
  const was = !!jsonOf(node).ordered
  const changes = was === ordered ? {} : ordered ? { ordered } : { ordered: undefined, start: undefined, reversed: undefined, type: undefined }
  const { start: _, reversed: __, ...plain } = wp?.root ?? { class: 'wp-block-list' }
  const root = ordered || !was ? (wp?.root ?? plain) : plain
  return wrapBlock('list', editJson(wp?.json ?? '', changes), element(ordered ? 'ol' : 'ul', root, writeBlocks(node.children)))
}

function writeRow(row: PmNode) {
  const cells = row.children.map((cell) => {
    const { colspan, rowspan, html } = cell.attrs as { colspan: number; rowspan: number; html: HtmlAttrs | null }
    const attrs = { ...html, ...(colspan > 1 && { colspan: String(colspan) }), ...(rowspan > 1 && { rowspan: String(rowspan) }) }
    return element(cell.type.name === 'tableHeader' ? 'th' : 'td', attrs, writeInline(cell.content))
  })
  return element('tr', undefined, cells.join(''))
}
