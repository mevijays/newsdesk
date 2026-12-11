// What the toolbar, menus and shortcuts do. Each function changes the editor and returns whether it could.

import type { Editor } from '@tiptap/core'
import type { Mark, Node as PmNode } from '@tiptap/pm/model'
import { NodeSelection, TextSelection, type EditorState, type Transaction } from '@tiptap/pm/state'
import { editJson, jsonOf, wpOf, type Wp } from './convert'
import { safeHref, withClasses, type HtmlAttrs } from './html'

export type BlockKind = 'paragraph' | 'heading2' | 'heading3' | 'heading4' | 'bulletList' | 'orderedList' | 'quote' | 'pullquote' | 'code'

/** The top-level block around the selection: its node, position and index. */
export function topBlock(state: EditorState) {
  const { $from } = state.selection
  if ($from.depth === 0) {
    const node = state.selection instanceof NodeSelection ? state.selection.node : null
    return node && { node, pos: $from.pos, index: $from.index(0) }
  }
  return { node: $from.node(1), pos: $from.before(1), index: $from.index(0) }
}

/** What kind of block the cursor is in, for the toolbar. */
export function currentKind(state: EditorState): BlockKind | null {
  const { $from } = state.selection
  for (let d = $from.depth; d > 0; d--) {
    const node = $from.node(d)
    const name = node.type.name
    if (name === 'bulletList' || name === 'orderedList' || name === 'quote' || name === 'pullquote') return name
    if (name === 'heading') return `heading${Math.min(4, Math.max(2, node.attrs.level))}` as BlockKind
    if (name === 'preformatted') return 'code'
  }
  return $from.parent.type.name === 'paragraph' ? 'paragraph' : null
}

/** Turns the paragraphs and headings in the selection into one kind. The attributes stay when the kind stays. */
function setTextblock(editor: Editor, typeName: 'paragraph' | 'heading', level?: number) {
  return editor
    .chain()
    .focus()
    .command(({ tr, state }) => {
      const type = state.schema.nodes[typeName]!
      const { from, to } = state.selection
      let changed = false
      state.doc.nodesBetween(from, to, (node, pos, parent, index) => {
        if (!/^(paragraph|heading)$/.test(node.type.name)) return true
        if (!parent?.canReplaceWith(index, index + 1, type)) return false
        const keep = node.type === type ? { origin: node.attrs.origin, wp: node.attrs.wp } : {}
        tr.setNodeMarkup(pos, type, { ...keep, ...(level && { level }) })
        changed = true
        return false
      })
      return changed
    })
    .run()
}

export function setKind(editor: Editor, kind: BlockKind): boolean {
  const current = currentKind(editor.state)
  switch (kind) {
    case 'paragraph':
      if (current === 'quote' || current === 'pullquote') return unwrapQuote(editor)
      if (current === 'bulletList' || current === 'orderedList') return editor.chain().focus().liftListItem('listItem').run()
      return setTextblock(editor, 'paragraph')
    case 'heading2':
    case 'heading3':
    case 'heading4':
      return setTextblock(editor, 'heading', Number(kind.slice(-1)))
    case 'bulletList':
    case 'orderedList':
      return editor.chain().focus().toggleList(kind, 'listItem').run()
    case 'quote':
      return current === 'quote' ? unwrapQuote(editor) : wrapInQuote(editor, 'quote')
    case 'pullquote':
      return current === 'pullquote' ? unwrapQuote(editor) : wrapInQuote(editor, 'pullquote')
    case 'code':
      return toCode(editor)
  }
}

/** The top-level blocks the selection touches: from, to and the nodes. */
function selectedBlocks(state: EditorState) {
  const { $from, $to } = state.selection
  if ($from.depth === 0) return null
  const from = $from.before(1)
  const to = $to.depth ? $to.after(1) : $to.pos
  const nodes: PmNode[] = []
  state.doc.forEach((node, pos) => {
    if (pos >= from && pos < to) nodes.push(node)
  })
  return { from, to, nodes }
}

function wrapInQuote(editor: Editor, type: 'quote' | 'pullquote') {
  const { state } = editor
  const range = selectedBlocks(state)
  const { schema } = state
  if (!range || !range.nodes.every((n) => n.type.spec.group?.split(' ').includes('quotable'))) return false
  const caption = schema.nodes.caption!.create()
  // A pull quote holds one paragraph: the text of the selected blocks, with line breaks between them.
  const content =
    type === 'quote'
      ? [...range.nodes, caption]
      : [schema.nodes.paragraph!.create(null, joinInline(range.nodes, schema.nodes.hardBreak!.create())), caption]
  const quote = schema.nodes[type]!.create(null, content)
  const tr = state.tr.replaceWith(range.from, range.to, quote)
  editor.view.dispatch(tr.setSelection(TextSelection.near(tr.doc.resolve(range.from + 2))).scrollIntoView())
  editor.view.focus()
  return true
}

function joinInline(nodes: readonly PmNode[], separator: PmNode): PmNode[] {
  const out: PmNode[] = []
  const add = (node: PmNode) => {
    if (node.isTextblock) {
      if (out.length) out.push(separator)
      node.content.forEach((n) => out.push(n))
    } else node.forEach(add)
  }
  nodes.forEach(add)
  return out
}

/** The quote's blocks, and its source line as a paragraph, take its place. */
function unwrapQuote(editor: Editor) {
  const { state } = editor
  const { $from } = state.selection
  for (let d = $from.depth; d > 0; d--) {
    const quote = $from.node(d)
    if (quote.type.name !== 'quote' && quote.type.name !== 'pullquote') continue
    const blocks = [...quote.children]
    const caption = blocks.pop()!
    if (caption.content.size) blocks.push(state.schema.nodes.paragraph!.create(null, caption.content))
    const tr = state.tr.replaceWith($from.before(d), $from.after(d), blocks)
    editor.view.dispatch(tr.setSelection(TextSelection.near(tr.doc.resolve(Math.min($from.pos - 1, tr.doc.content.size)))))
    editor.view.focus()
    return true
  }
  return false
}

function toCode(editor: Editor) {
  const { state } = editor
  const range = selectedBlocks(state)
  if (!range || !range.nodes.every((n) => n.type.name === 'paragraph')) return false
  const text = range.nodes.map((n) => n.textContent).join('\n')
  const code = state.schema.nodes.preformatted!.create({ kind: 'code' }, text ? state.schema.text(text) : null)
  const tr = state.tr.replaceWith(range.from, range.to, code)
  editor.view.dispatch(tr.setSelection(TextSelection.near(tr.doc.resolve(range.from + 1))))
  editor.view.focus()
  return true
}

/**
 * Puts a block after the block with the cursor, or in place of it if that is an empty paragraph.
 * The cursor goes into the new block's text, or the block is selected.
 */
export function insertBlock(editor: Editor, nodes: PmNode | PmNode[], at?: number) {
  const { state } = editor
  const list = [nodes].flat()
  const top = at === undefined ? topBlock(state) : null
  const empty = top?.node.type.name === 'paragraph' && top.node.content.size === 0
  const pos = at ?? (top ? (empty ? top.pos : top.pos + top.node.nodeSize) : state.doc.content.size)
  const tr = state.tr
  if (empty && at === undefined) tr.replaceWith(pos, pos + top!.node.nodeSize, list)
  else tr.insert(pos, list)
  const first = tr.doc.nodeAt(pos)!
  const inside = TextSelection.findFrom(tr.doc.resolve(pos), 1, true)
  const selection = first.isAtom || !inside || inside.from > pos + first.nodeSize ? NodeSelection.create(tr.doc, pos) : inside
  editor.view.dispatch(tr.setSelection(selection).scrollIntoView())
  editor.view.focus()
}

/** Moves the top-level block with the cursor one place up (-1) or down (1). */
export function moveBlock(editor: Editor, direction: -1 | 1, pos?: number): boolean {
  const { state } = editor
  const top = pos === undefined ? topBlock(state) : { node: state.doc.nodeAt(pos)!, pos, index: state.doc.resolve(pos).index(0) }
  if (!top) return false
  const otherIndex = top.index + direction
  if (otherIndex < 0 || otherIndex >= state.doc.childCount) return false
  const other = state.doc.child(otherIndex)
  const from = direction < 0 ? top.pos - other.nodeSize : top.pos
  const to = direction < 0 ? top.pos + top.node.nodeSize : top.pos + top.node.nodeSize + other.nodeSize
  const pair = direction < 0 ? [top.node, other] : [other, top.node]
  const tr = state.tr.replaceWith(from, to, pair)
  const newPos = direction < 0 ? from : from + other.nodeSize
  const offset = state.selection.from - top.pos
  const selection =
    state.selection instanceof NodeSelection
      ? NodeSelection.create(tr.doc, newPos)
      : TextSelection.near(tr.doc.resolve(Math.min(newPos + Math.max(offset, 1), tr.doc.content.size)))
  editor.view.dispatch(tr.setSelection(selection).scrollIntoView())
  return true
}

export function removeBlock(editor: Editor, pos: number) {
  const node = editor.state.doc.nodeAt(pos)
  if (!node) return
  const tr = editor.state.tr.delete(pos, pos + node.nodeSize)
  if (!tr.doc.childCount) tr.insert(0, editor.state.schema.nodes.paragraph!.create())
  editor.view.dispatch(tr.setSelection(TextSelection.near(tr.doc.resolve(Math.min(pos, tr.doc.content.size)))))
  editor.view.focus()
}

/** Changes the markup attributes of the node at pos. */
export function setWp(editor: Editor, pos: number, change: (wp: Wp, node: PmNode) => Wp) {
  const node = editor.state.doc.nodeAt(pos)
  if (!node) return
  const wp = change(wpOf(node) ?? { json: '', root: {} }, node)
  editor.view.dispatch(editor.state.tr.setNodeMarkup(pos, null, { ...node.attrs, wp }))
}

export type TextAlign = 'left' | 'center' | 'right' | ''

/**
 * Aligns paragraphs and headings with the attribute WordPress 6.8 writes and 7.x still reads,
 * or with the newer one if the block already uses it.
 */
export function setTextAlign(editor: Editor, align: TextAlign) {
  const { state } = editor
  const tr = state.tr
  state.doc.nodesBetween(state.selection.from, state.selection.to, (node, pos) => {
    if (!/^(paragraph|heading)$/.test(node.type.name)) return true
    const wp = wpOf(node) ?? { json: '', root: node.type.name === 'heading' ? { class: 'wp-block-heading' } : {} }
    tr.setNodeMarkup(pos, null, { ...node.attrs, wp: alignedWp(wp, node, align) })
    return false
  })
  if (!tr.docChanged) return false
  editor.view.dispatch(tr)
  return true
}

function alignedWp(wp: Wp, node: PmNode, align: TextAlign): Wp {
  const json = jsonOf(node)
  const style = (json.style ?? {}) as { typography?: Record<string, unknown> }
  const value = align || undefined
  let edited: string
  if (style.typography?.textAlign !== undefined) {
    const typography = { ...style.typography, textAlign: value }
    edited = editJson(wp.json, { style: { ...style, typography } })
  } else edited = editJson(wp.json, { [node.type.name === 'heading' ? 'textAlign' : 'align']: value })
  // WordPress drops the drop cap of a centred or right-aligned paragraph.
  const dropCap = json.dropCap === true && (align === '' || align === 'left')
  const add = [...(value ? [`has-text-align-${value}`] : []), ...(dropCap ? ['has-drop-cap'] : [])]
  const root = withClasses(wp.root, add, (c) => c.startsWith('has-text-align-') || (json.dropCap === true && c === 'has-drop-cap'))
  return { ...wp, json: edited, root }
}

/* Links */

export function linkAt(state: EditorState): Mark | null {
  const { $from, empty, from, to } = state.selection
  const type = state.schema.marks.link!
  if (empty) return type.isInSet($from.marks()) ?? type.isInSet($from.nodeAfter?.marks ?? []) ?? null
  let found: Mark | null = null
  state.doc.nodesBetween(from, to, (node) => void (found ??= type.isInSet(node.marks) ?? null))
  return found
}

/** The range of the link around the cursor. */
export function linkRange(state: EditorState): { from: number; to: number } | null {
  const { $from } = state.selection
  const mark = linkAt(state)
  if (!mark) return null
  const ranges: { from: number; to: number }[] = []
  $from.parent.forEach((child, offset) => {
    if (!mark.isInSet(child.marks)) return
    const pos = $from.start() + offset
    const last = ranges.at(-1)
    if (last?.to === pos) last.to = pos + child.nodeSize
    else ranges.push({ from: pos, to: pos + child.nodeSize })
  })
  return ranges.find((r) => r.from <= $from.pos && r.to >= $from.pos) ?? null
}

/** Normal addresses get "https://", e-mail addresses "mailto:". Null if the address may not be linked. */
export function normalHref(input: string): string | null {
  const text = input.trim()
  if (!text) return null
  if (/^[^\s@/:]+@[^\s@/]+\.[^\s@/]+$/.test(text)) return `mailto:${text}`
  if (/^(www\.)?[a-z0-9-]+(\.[a-z0-9-]+)+(\/\S*)?$/i.test(text)) return `https://${text}`
  return safeHref(text)
}

/** The attributes WordPress writes for a link, keeping any others the link already had. */
export function linkAttrs(href: string, newTab: boolean, old: HtmlAttrs | null): HtmlAttrs {
  const { target: _, rel = '', ...rest } = old ?? {}
  const tokens = rel.split(/\s+/).filter((t) => t && t !== 'noopener' && t !== 'noreferrer')
  if (newTab) tokens.push('noopener')
  return { ...rest, href, ...(newTab && { target: '_blank' }), ...(tokens.length && { rel: tokens.join(' ') }) }
}

/** Sets the link on the selection, or on the link around the cursor, or inserts the address as linked text. */
export function setLink(editor: Editor, href: string, newTab: boolean, range?: { from: number; to: number }) {
  const { state } = editor
  const type = state.schema.marks.link!
  const old = linkAt(state)
  const target = range ?? linkRange(state) ?? state.selection
  const mark = type.create({ tag: 'a', html: linkAttrs(href, newTab, old?.attrs.html ?? null) })
  let tr: Transaction = state.tr
  if (target.from === target.to) {
    tr = tr.insert(target.from, state.schema.text(href, [mark]))
  } else {
    tr = tr.removeMark(target.from, target.to, type).addMark(target.from, target.to, mark)
  }
  editor.view.dispatch(tr.scrollIntoView())
  editor.view.focus()
}

export function removeLink(editor: Editor) {
  const range = linkRange(editor.state) ?? editor.state.selection
  editor.view.dispatch(editor.state.tr.removeMark(range.from, range.to, editor.state.schema.marks.link!))
  editor.view.focus()
}

/* Formatting */

export function toggleMark(editor: Editor, name: string) {
  return editor.chain().focus().toggleMark(name).run()
}

export function clearFormatting(editor: Editor) {
  return editor.chain().focus().unsetAllMarks().run()
}

export function isMarkActive(state: EditorState, name: string) {
  const type = state.schema.marks[name]!
  const { from, to, empty, $from } = state.selection
  if (empty) return !!type.isInSet(state.storedMarks ?? $from.marks())
  return state.doc.rangeHasMark(from, to, type)
}

/** A paragraph after the block at pos, with the cursor in it. */
export function paragraphAfter(editor: Editor, pos: number) {
  const node = editor.state.doc.nodeAt(pos)!
  const after = pos + node.nodeSize
  const tr = editor.state.tr.insert(after, editor.state.schema.nodes.paragraph!.create())
  editor.view.dispatch(tr.setSelection(TextSelection.create(tr.doc, after + 1)).scrollIntoView())
  return true
}
