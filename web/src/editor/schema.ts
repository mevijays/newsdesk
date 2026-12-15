// The editor document. Each node that stands for a WordPress block keeps its Origin and the parts of its markup
// that are not text (see convert.ts). What is shown here is only for editing; the markup comes from convert.ts.

import { Mark, Node, type Attributes, type NodeConfig } from '@tiptap/core'
import { Table, TableCell, TableHeader, TableRow } from '@tiptap/extension-table'
import { getSchema, type AnyExtension } from '@tiptap/core'
import type { Node as PmNode, Schema } from '@tiptap/pm/model'
import { jsonOf, wpOf } from './convert'
import { safeHref, type HtmlAttrs } from './html'

const blockAttrs: Attributes = {
  origin: { default: null, rendered: false, keepOnSplit: false },
  wp: { default: null, rendered: false, keepOnSplit: false },
}

/** A colour in the story may stay visible; nothing else from its style attribute reaches the page. */
export function safeStyle(style: string | undefined): string | undefined {
  if (!style) return undefined
  const probe = document.createElement('span')
  probe.style.cssText = style
  const kept = ['color', 'background-color', 'text-align']
    .map((name) => [name, probe.style.getPropertyValue(name)])
    .filter(([, value]) => value && !/url\(|var\(|expression/i.test(value!))
  return kept.map(([name, value]) => `${name}:${value}`).join(';') || undefined
}

/** The alignment a block has in its markup: "left", "center", "right" or "". */
export function alignOf(node: PmNode): string {
  const cls = wpOf(node)?.root.class ?? ''
  return /(?:^|\s)has-text-align-(left|center|right)(?:\s|$)/.exec(cls)?.[1] ?? ''
}

const shown = (node: PmNode, extra: Record<string, string | undefined> = {}) => ({
  style: [alignOf(node) && `text-align:${alignOf(node)}`, safeStyle(wpOf(node)?.root.style)].filter(Boolean).join(';') || undefined,
  ...extra,
})

const block = (name: string, spec: Partial<NodeConfig>) =>
  Node.create({ name, group: 'block', ...spec, addAttributes: () => ({ ...blockAttrs, ...spec.addAttributes?.call(null as never) }) })

const Doc = Node.create({ name: 'doc', topNode: true, content: 'block+' })
const Text = Node.create({ name: 'text', group: 'inline' })

const Paragraph = block('paragraph', {
  group: 'block quotable',
  content: 'inline*',
  priority: 1000,
  parseHTML: () => [{ tag: 'p' }],
  renderHTML: ({ node }) => ['p', shown(node), 0],
})

const Heading = block('heading', {
  group: 'block quotable',
  content: 'inline*',
  defining: true,
  addAttributes: () => ({ level: { default: 2, rendered: false } }),
  parseHTML: () => [1, 2, 3, 4, 5, 6].map((level) => ({ tag: `h${level}`, attrs: { level: Math.max(2, level) } })),
  renderHTML: ({ node }) => [`h${node.attrs.level}`, shown(node), 0],
})

const BulletList = block('bulletList', {
  group: 'block quotable list',
  content: 'listItem+',
  parseHTML: () => [{ tag: 'ul' }],
  renderHTML: () => ['ul', 0],
})

const OrderedList = block('orderedList', {
  group: 'block quotable list',
  content: 'listItem+',
  parseHTML: () => [{ tag: 'ol' }],
  renderHTML: ({ node }) => {
    const { start, reversed } = jsonOf(node)
    return ['ol', { start: typeof start === 'number' ? String(start) : undefined, reversed: reversed ? '' : undefined }, 0]
  },
})

const ListItem = block('listItem', {
  group: '',
  content: 'paragraph list*',
  defining: true,
  parseHTML: () => [{ tag: 'li' }],
  renderHTML: () => ['li', 0],
  // The default Enter would put two paragraphs in one item, which this schema does not allow, so it did nothing.
  // Enter starts the next item, or leaves the list from an empty one; Tab and Shift-Tab nest and un-nest.
  addKeyboardShortcuts() {
    return {
      Enter: () => this.editor.commands.splitListItem(this.name),
      Tab: () => this.editor.commands.sinkListItem(this.name),
      'Shift-Tab': () => this.editor.commands.liftListItem(this.name),
    }
  },
})

/** The caption of an image, table, gallery or embed, and the source line of a quote. Empty ones are not written. */
const Caption = Node.create({
  name: 'caption',
  content: 'inline*',
  isolating: true,
  parseHTML: () => [{ tag: 'figcaption' }, { tag: 'cite' }],
  renderHTML: () => ['figcaption', { class: 'nd-caption' }, 0],
})

const Quote = block('quote', {
  content: 'quotable+ caption',
  defining: true,
  parseHTML: () => [{ tag: 'blockquote' }],
  renderHTML: ({ node }) => ['blockquote', shown(node, { class: 'nd-quote' }), 0],
})

const Pullquote = block('pullquote', {
  content: 'paragraph caption',
  defining: true,
  renderHTML: ({ node }) => ['figure', shown(node, { class: 'nd-pullquote' }), 0],
})

/** The caption is the node's own text; the picture is drawn by the node view. */
const Image = block('image', {
  content: 'inline*',
  isolating: true,
  draggable: true,
  selectable: true,
  renderHTML: () => ['figure', { class: 'nd-image' }, ['figcaption', { class: 'nd-caption' }, 0]],
})

const Gallery = block('gallery', {
  content: 'image+ caption',
  isolating: true,
  renderHTML: () => ['figure', { class: 'nd-gallery' }, 0],
})

const Embed = block('embed', {
  content: 'inline*',
  isolating: true,
  draggable: true,
  selectable: true,
  renderHTML: () => ['figure', { class: 'nd-embed' }, ['figcaption', { class: 'nd-caption' }, 0]],
})

const TableBlock = block('tableBlock', {
  content: 'table caption',
  isolating: true,
  renderHTML: () => ['figure', { class: 'nd-table' }, 0],
})

const Separator = block('separator', {
  atom: true,
  selectable: true,
  draggable: true,
  parseHTML: () => [{ tag: 'hr' }],
  renderHTML: () => ['div', { class: 'nd-separator' }, ['hr']],
})

const More = block('more', {
  atom: true,
  selectable: true,
  draggable: true,
  renderHTML: () => ['div', { class: 'nd-more' }, ['span', 'Read more']],
})

/** Code, preformatted text and verse. Line breaks are part of the text. */
const Preformatted = block('preformatted', {
  content: 'inline*',
  code: true,
  marks: '_',
  whitespace: 'pre',
  defining: true,
  addAttributes: () => ({ kind: { default: 'code', rendered: false } }),
  parseHTML: () => [{ tag: 'pre', preserveWhitespace: 'full' }],
  renderHTML: ({ node }) => ['pre', { class: `nd-pre nd-${node.attrs.kind}` }, 0],
})

/** A block that cannot be edited here: it is kept exactly as it was. Classic-editor text is one too. */
const Locked = Node.create({
  name: 'locked',
  group: 'block',
  atom: true,
  selectable: true,
  draggable: true,
  addAttributes: () => ({
    origin: { default: null, rendered: false },
    name: { default: '', rendered: false },
    classic: { default: false, rendered: false },
  }),
  renderHTML: () => ['div', { class: 'nd-locked' }],
})

const HardBreak = Node.create({
  name: 'hardBreak',
  group: 'inline',
  inline: true,
  selectable: false,
  linebreakReplacement: true,
  parseHTML: () => [{ tag: 'br' }],
  renderHTML: () => ['br'],
  addKeyboardShortcuts() {
    return {
      'Shift-Enter': () =>
        this.editor.commands.command(({ tr }) => {
          tr.replaceSelectionWith(this.type.create()).scrollIntoView()
          return true
        }),
    }
  },
})

/** Inline HTML that is kept as it is, such as a footnote mark or an inline picture. */
const RawInline = Node.create({
  name: 'rawInline',
  group: 'inline',
  inline: true,
  atom: true,
  addAttributes: () => ({ source: { default: '', rendered: false } }),
  renderHTML: ({ node }) => {
    const tag = /^<!--/.test(node.attrs.source) ? 'comment' : (/^<([a-z0-9-]+)/i.exec(node.attrs.source)?.[1]?.toLowerCase() ?? 'html')
    return ['span', { class: 'nd-raw', title: 'Kept as it is', 'data-tag': tag }, tag === 'img' ? 'picture' : tag]
  },
})

/** Marks know the tag they came from and its attributes, so that <b class="x"> stays <b class="x">. */
const SAFE_TAGS = new Set('strong b em i s del strike code sub sup mark abbr cite q small ins u kbd samp var dfn time bdi big tt'.split(' '))

function mark(name: string, tag: string, extra: Partial<Parameters<typeof Mark.create>[0]> = {}) {
  return Mark.create({
    name,
    ...extra,
    addAttributes: () => ({ tag: { default: tag, rendered: false }, html: { default: null, rendered: false } }),
    parseHTML: () => [{ tag, getAttrs: () => ({ tag }) }],
    renderHTML: ({ mark: m }) => {
      const html = (m.attrs.html ?? {}) as HtmlAttrs
      const shownTag = SAFE_TAGS.has(m.attrs.tag) ? m.attrs.tag : 'span'
      return [shownTag, { style: safeStyle(html.style), title: html.title, dir: html.dir }, 0]
    },
  })
}

const Link = Mark.create({
  name: 'link',
  inclusive: false,
  priority: 1100,
  addAttributes: () => ({ tag: { default: 'a', rendered: false }, html: { default: null, rendered: false } }),
  renderHTML: ({ mark: m }) => {
    const html = (m.attrs.html ?? {}) as HtmlAttrs
    return ['a', { href: html.href && (safeHref(html.href) ?? undefined), title: html.title, class: 'nd-link', rel: 'noopener noreferrer' }, 0]
  },
})

export const schemaExtensions: AnyExtension[] = [
  Doc,
  Text,
  Paragraph,
  Heading,
  BulletList,
  OrderedList,
  ListItem,
  Caption,
  Quote,
  Pullquote,
  Image,
  Gallery,
  Embed,
  TableBlock,
  Table.extend({
    group: '',
    addAttributes: () => ({}),
    renderHTML: () => ['table', ['tbody', 0]],
  }).configure({ resizable: false, View: null, allowTableNodeSelection: false }),
  TableRow.extend({
    addAttributes: () => ({ section: { default: 'body', rendered: false } }),
    renderHTML: ({ node }) => ['tr', { class: node.attrs.section === 'body' ? undefined : `nd-${node.attrs.section}` }, 0],
  }),
  ...[TableCell, TableHeader].map((cell) =>
    cell.extend({
      content: 'inline*',
      addAttributes: () => ({
        colspan: { default: 1, rendered: false },
        rowspan: { default: 1, rendered: false },
        colwidth: { default: null, rendered: false },
        html: { default: null, rendered: false },
      }),
      renderHTML: ({ node }) => {
        const html = (node.attrs.html ?? {}) as HtmlAttrs
        const span = (n: number) => (n > 1 ? String(n) : undefined)
        const align = html['data-align']
        return [
          cell.name === 'tableHeader' ? 'th' : 'td',
          { colspan: span(node.attrs.colspan), rowspan: span(node.attrs.rowspan), style: align ? `text-align:${align}` : undefined },
          0,
        ]
      },
    }),
  ),
  Separator,
  More,
  Preformatted,
  Locked,
  HardBreak,
  RawInline,
  Link,
  mark('bold', 'strong'),
  mark('italic', 'em'),
  mark('strike', 's'),
  mark('code', 'code'),
  mark('subscript', 'sub', { excludes: 'superscript' }),
  mark('superscript', 'sup', { excludes: 'subscript' }),
  mark('span', 'span', { excludes: '' }),
]

let shared: Schema | null = null
/** The schema without an editor, for converting and tests. */
export const storySchema = () => (shared ??= getSchema(schemaExtensions))
