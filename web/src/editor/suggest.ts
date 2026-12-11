// AI suggestions and rewrites in the editor. The text blocks are read with keys whose positions follow every
// later edit, so a suggestion that arrives minutes later still lands in the right place. A suggestion or rewrite
// is applied only while the text it was made for is still there; otherwise it is reported as outdated.
// Each change is one transaction, so one undo takes it back.

import { Extension } from '@tiptap/core'
import { Fragment, Slice, type Node as PmNode } from '@tiptap/pm/model'
import { Plugin, PluginKey, type EditorState, type Transaction } from '@tiptap/pm/state'
import { Decoration, DecorationSet, type EditorView } from '@tiptap/pm/view'

export interface AIBlock {
  key: string
  text: string
}

/** A suggestion to highlight: `find` is the text from `start` to `end` (string indexes) of block `key`. */
export interface SuggestionMark {
  id: string
  key: string
  start: number
  end: number
  find: string
  kind: string
}

export interface SuggestionChange {
  id: string
  find: string
  replace: string
}

interface SuggestState {
  /** Block positions by key, from the last read, mapped through every change since. */
  blocks: Map<string, number>
  /** The blocks' text as it was read. */
  read: Map<string, string>
  marks: DecorationSet
  current: string | null
  /** Blocks or a range waiting for a rewrite. */
  target: { from: number; to: number } | null
}

type Meta = Partial<SuggestState>

export const suggestKey = new PluginKey<SuggestState>('ai-suggest')

/** Inline leaves (pictures, line breaks) count as one character, as their positions do. */
export function blockText(block: PmNode): string {
  let text = ''
  block.forEach((child) => {
    text += child.isText ? child.text! : child.type.name === 'hardBreak' ? '\n' : '￼'
  })
  return text
}

const textAt = (doc: PmNode, from: number, to: number) => doc.textBetween(from, to, '\n\n', (n) => (n.type.name === 'hardBreak' ? '\n' : '￼'))

function mapBlocks(blocks: Map<string, number>, tr: Transaction) {
  const out = new Map<string, number>()
  for (const [key, pos] of blocks) {
    const r = tr.mapping.mapResult(pos, 1)
    if (!r.deleted) out.set(key, r.pos)
  }
  return out
}

const empty: SuggestState = { blocks: new Map(), read: new Map(), marks: DecorationSet.empty, current: null, target: null }

export const suggestPlugin = () =>
  new Plugin<SuggestState>({
    key: suggestKey,
    state: {
      init: () => empty,
      apply(tr, old) {
        const meta = tr.getMeta(suggestKey) as Meta | undefined
        let next = old
        if (tr.docChanged) {
          let target = old.target
          if (target) {
            const from = tr.mapping.mapResult(target.from, 1)
            const to = tr.mapping.mapResult(target.to, -1)
            target = from.deleted && to.deleted ? null : { from: from.pos, to: Math.max(from.pos, to.pos) }
          }
          next = { ...old, blocks: mapBlocks(old.blocks, tr), marks: old.marks.map(tr.mapping, tr.doc), target }
        }
        return meta ? { ...next, ...meta } : next
      },
    },
    props: {
      decorations(state) {
        const s = suggestKey.getState(state)!
        let set = s.marks
        if (s.current) {
          const [mark] = s.marks.find(undefined, undefined, (spec) => spec.id === s.current)
          if (mark) set = set.add(state.doc, [Decoration.inline(mark.from, mark.to, { class: 'nd-suggest-current' })])
        }
        if (s.target && s.target.to > s.target.from) {
          set = set.add(state.doc, [Decoration.inline(s.target.from, s.target.to, { class: 'nd-rewrite-target' })])
        }
        return set
      },
    },
  })

export const Suggestions = Extension.create({ name: 'aiSuggestions', addProseMirrorPlugins: () => [suggestPlugin()] })

const stateOf = (state: EditorState) => suggestKey.getState(state) ?? empty

/** Every text block with words in it, in order, keyed for later. */
export function readBlocks(view: EditorView): AIBlock[] {
  const blocks = new Map<string, number>()
  const read = new Map<string, string>()
  const out: AIBlock[] = []
  let n = 0
  view.state.doc.descendants((node, pos) => {
    if (!node.isTextblock) return true
    const text = blockText(node)
    if (node.type.name !== 'codeBlock' && /[\p{L}\p{N}]/u.test(text)) {
      const key = `b${n++}`
      blocks.set(key, pos)
      read.set(key, text)
      out.push({ key, text })
    }
    return false
  })
  view.dispatch(view.state.tr.setMeta(suggestKey, { blocks, read }).setMeta('addToHistory', false))
  return out
}

/** Where a block's text starts now, if the block still exists. */
function blockStart(state: EditorState, key: string): { pos: number; node: PmNode } | null {
  const pos = stateOf(state).blocks.get(key)
  if (pos === undefined) return null
  const node = state.doc.nodeAt(pos)
  return node?.isTextblock ? { pos: pos + 1, node } : null
}

const indexesOf = (text: string, find: string) => {
  const out: number[] = []
  for (let i = text.indexOf(find); i >= 0 && find; i = text.indexOf(find, i + 1)) out.push(i)
  return out
}

/**
 * Where a suggestion is in the block now. The writer may have typed in the same block since it was read: then
 * the same occurrence of the text is looked for, as long as the occurrences can still be told apart.
 */
function placeNow(state: EditorState, m: SuggestionMark): number | null {
  const block = blockStart(state, m.key)
  if (!block) return null
  const now = blockText(block.node)
  if (now.slice(m.start, m.end) === m.find && now === stateOf(state).read.get(m.key)) return block.pos + m.start
  const before = stateOf(state).read.get(m.key) ?? ''
  if (before.slice(m.start, m.end) !== m.find) return null
  const was = indexesOf(before, m.find)
  const is = indexesOf(now, m.find)
  if (is.length === 1 && was.length === 1) return block.pos + is[0]!
  if (is.length === was.length && is.length > 0) return block.pos + is[was.indexOf(m.start)]!
  return null
}

/** Highlights the suggestions that still match the text. Returns the ids of those that do not. */
export function showSuggestions(view: EditorView, items: SuggestionMark[]): string[] {
  const outdated: string[] = []
  const decos: Decoration[] = []
  for (const m of items) {
    const at = placeNow(view.state, m)
    if (at === null) {
      outdated.push(m.id)
      continue
    }
    decos.push(Decoration.inline(at, at + m.end - m.start, { class: `nd-suggest nd-suggest-${m.kind}`, 'data-suggestion': m.id }, { id: m.id, find: m.find }))
  }
  view.dispatch(view.state.tr.setMeta(suggestKey, { marks: DecorationSet.create(view.state.doc, decos) }).setMeta('addToHistory', false))
  return outdated
}

function markOf(state: EditorState, id: string) {
  const [mark] = stateOf(state).marks.find(undefined, undefined, (spec) => spec.id === id)
  return mark ?? null
}

/** The ids whose highlighted text no longer reads as it did. */
export function outdatedSuggestions(state: EditorState, ids: string[]): string[] {
  return ids.filter((id) => {
    const mark = markOf(state, id)
    return !mark || mark.from === mark.to || textAt(state.doc, mark.from, mark.to) !== (mark.spec as { find: string }).find
  })
}

/** Applies the changes whose text is still there, in one step. Returns the ids applied. */
export function applySuggestions(view: EditorView, changes: SuggestionChange[]): string[] {
  const { state } = view
  const stale = new Set(
    outdatedSuggestions(
      state,
      changes.map((c) => c.id),
    ),
  )
  const ready = changes
    .filter((c) => !stale.has(c.id))
    .map((c) => ({ ...c, mark: markOf(state, c.id)! }))
    .filter((c) => c.find === (c.mark.spec as { find: string }).find)
    .sort((a, b) => b.mark.from - a.mark.from)
  if (!ready.length) return []
  const tr = state.tr
  for (const { mark, replace } of ready) {
    const marks = state.doc.resolve(mark.from).marksAcross(state.doc.resolve(mark.to)) ?? []
    if (replace) tr.replaceWith(mark.from, mark.to, state.schema.text(replace, marks))
    else tr.delete(mark.from, mark.to)
  }
  const applied = new Set(ready.map((c) => c.id))
  const left = stateOf(state).marks.map(tr.mapping, tr.doc)
  tr.setMeta(suggestKey, { marks: left.remove(left.find(undefined, undefined, (spec) => applied.has(spec.id))) })
  view.dispatch(tr)
  return [...applied]
}

export function dropSuggestions(view: EditorView, ids: string[]) {
  const { marks, current } = stateOf(view.state)
  const gone = new Set(ids)
  view.dispatch(
    view.state.tr
      .setMeta(suggestKey, {
        marks: marks.remove(marks.find(undefined, undefined, (spec) => gone.has(spec.id))),
        ...(current && gone.has(current) ? { current: null } : {}),
      })
      .setMeta('addToHistory', false),
  )
}

export function clearSuggestions(view: EditorView) {
  view.dispatch(view.state.tr.setMeta(suggestKey, { marks: DecorationSet.empty, current: null, target: null }).setMeta('addToHistory', false))
}

/** Marks a suggestion as the current one and shows it, without moving focus from the panel. */
export function focusSuggestion(view: EditorView, id: string | null) {
  const tr = view.state.tr.setMeta(suggestKey, { current: id }).setMeta('addToHistory', false)
  view.dispatch(tr)
  if (!id) return
  const el = view.dom.querySelector(`[data-suggestion="${CSS.escape(id)}"]`)
  el?.scrollIntoView?.({ block: 'center', behavior: 'smooth' })
}

export interface RewriteSource {
  text: string
  /** The selection holds pictures or other blocks that a rewrite would remove. */
  objects: boolean
  /** The whole story rather than a selection. */
  whole: boolean
}

/** The selected text, remembered as the rewrite target; null without a text selection. */
export function selectionForRewrite(view: EditorView): RewriteSource | null {
  const { state } = view
  const { from, to, empty } = state.selection
  if (empty) return null
  let objects = false
  state.doc.nodesBetween(from, to, (node) => {
    if (node.isAtom && !node.isText && node.type.name !== 'hardBreak') objects = true
    return !objects
  })
  const text = textAt(state.doc, from, to).trim()
  if (!text) return null
  view.dispatch(state.tr.setMeta(suggestKey, { target: { from, to } }).setMeta('addToHistory', false))
  return { text, objects, whole: false }
}

/** The whole story as text blocks separated by blank lines; the blocks are remembered for replacing. */
export function storyForRewrite(view: EditorView): RewriteSource | null {
  const blocks = readBlocks(view)
  view.dispatch(view.state.tr.setMeta(suggestKey, { target: null }).setMeta('addToHistory', false))
  const text = blocks.map((b) => b.text.replace(/￼/g, '').trim()).join('\n\n')
  return text ? { text, objects: false, whole: true } : null
}

export function clearTarget(view: EditorView) {
  view.dispatch(view.state.tr.setMeta(suggestKey, { target: null }).setMeta('addToHistory', false))
}

const paragraphs = (text: string) =>
  text
    .split(/\n\s*\n/)
    .map((p) => p.trim())
    .filter(Boolean)

/**
 * Puts the rewritten text in place of what was sent, if that is still unchanged: the selection, or for the
 * whole story the text blocks one by one, keeping pictures and other blocks where they are.
 */
export function replaceForRewrite(view: EditorView, source: RewriteSource, text: string): boolean {
  const { state } = view
  const parts = paragraphs(text)
  if (!parts.length) return false
  const para = state.schema.nodes.paragraph!
  const tr = state.tr
  if (!source.whole) {
    const target = stateOf(state).target
    if (!target || textAt(state.doc, target.from, target.to).trim() !== source.text) return false
    const nodes = parts.map((p) => para.create(null, state.schema.text(p)))
    tr.replaceRange(target.from, target.to, new Slice(Fragment.from(nodes), 1, 1))
  } else {
    const blocks = [...stateOf(state).blocks.entries()]
      .map(([, pos]) => ({ pos, node: state.doc.nodeAt(pos) }))
      .filter((b): b is { pos: number; node: PmNode } => !!b.node?.isTextblock)
      .sort((a, b) => a.pos - b.pos)
    const current = blocks.map((b) => blockText(b.node).replace(/￼/g, '').trim()).join('\n\n')
    if (!blocks.length || current !== source.text) return false
    // New paragraphs beyond the old ones go after the top-level block of the last old one.
    const last = blocks.at(-1)!
    const $last = state.doc.resolve(last.pos)
    const after = $last.depth === 0 ? last.pos + last.node.nodeSize : $last.after(1)
    if (parts.length > blocks.length) {
      tr.insert(
        after,
        parts.slice(blocks.length).map((p) => para.create(null, state.schema.text(p))),
      )
    }
    for (let i = blocks.length - 1; i >= 0; i--) {
      const { pos, node } = blocks[i]!
      if (i < parts.length) {
        tr.replaceWith(pos + 1, pos + node.nodeSize - 1, state.schema.text(parts[i]!))
      } else if (state.doc.resolve(pos).depth === 0) {
        tr.delete(pos, pos + node.nodeSize)
      } else {
        tr.delete(pos + 1, pos + node.nodeSize - 1) // inside a list or quote: empty it rather than break the structure
      }
    }
  }
  tr.setMeta(suggestKey, { target: null })
  view.dispatch(tr.scrollIntoView())
  return true
}
