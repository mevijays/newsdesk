// Find and replace. Matching ignores invisible characters and treats a precomposed letter with a nukta and
// the letter followed by a nukta as the same, so that Hindi typed on different keyboards is found.

import type { Node as PmNode } from '@tiptap/pm/model'
import { Plugin, PluginKey, TextSelection, type EditorState, type Transaction } from '@tiptap/pm/state'
import { Decoration, DecorationSet, type EditorView } from '@tiptap/pm/view'
import type { Origin } from './convert'
import { foldChar, plainText } from './text'

export interface Range {
  from: number
  to: number
}

export interface FindState {
  query: string
  caseSensitive: boolean
  matches: Range[]
  current: number
  /** Matches in blocks that cannot be edited here, which replacing does not reach. */
  locked: number
  decorations: DecorationSet
}

type FindMeta = Partial<Pick<FindState, 'query' | 'caseSensitive' | 'current'>>

export const findKey = new PluginKey<FindState>('find')

const fold = (text: string, caseSensitive: boolean) => {
  const folded = text.replace(/[^]/gu, foldChar)
  return caseSensitive ? folded : folded.toLowerCase()
}
/** A match may not end in front of a nukta or other combining mark: that would be part of another letter. */
const JOINS_PREVIOUS = /[\u093c\u09bc\u0a3c\u0300-\u036f]/

/** Finds the text in each paragraph, heading, caption and cell. */
export function findMatches(doc: PmNode, query: string, caseSensitive: boolean): Range[] {
  const needle = fold(query, caseSensitive)
  const found: Range[] = []
  if (!needle) return found
  doc.descendants((block, pos) => {
    if (!block.isTextblock) return true
    let text = ''
    const at: number[] = []
    block.forEach((child, offset) => {
      const start = pos + 1 + offset
      if (!child.isText) {
        text += '\ufffc'
        at.push(start)
        return
      }
      let i = 0
      for (const c of child.text!) {
        for (const unit of fold(c, caseSensitive)) {
          text += unit
          at.push(start + i)
        }
        i += c.length
      }
    })
    at.push(pos + block.nodeSize - 1)
    for (let i = text.indexOf(needle); i >= 0; i = text.indexOf(needle, i + 1)) {
      const end = i + needle.length
      const whole = (i === 0 || at[i] !== at[i - 1]) && at[end] !== at[end - 1] && !JOINS_PREVIOUS.test(text[end] ?? '')
      if (whole) found.push({ from: at[i]!, to: at[end]! })
    }
    return false
  })
  return found
}

function countLocked(doc: PmNode, query: string, caseSensitive: boolean): number {
  const needle = fold(query, caseSensitive)
  let count = 0
  if (!needle) return count
  doc.forEach((node) => {
    if (node.type.name !== 'locked') return
    const text = fold(plainText((node.attrs.origin as Origin).source), caseSensitive)
    for (let i = text.indexOf(needle); i >= 0; i = text.indexOf(needle, i + needle.length)) count++
  })
  return count
}

function decorate(doc: PmNode, matches: Range[], current: number) {
  return DecorationSet.create(
    doc,
    matches.map((m, i) => Decoration.inline(m.from, m.to, { class: i === current ? 'nd-match nd-match-current' : 'nd-match' })),
  )
}

const empty: FindState = { query: '', caseSensitive: false, matches: [], current: -1, locked: 0, decorations: DecorationSet.empty }

export const findPlugin = () =>
  new Plugin<FindState>({
    key: findKey,
    state: {
      init: () => empty,
      apply(tr, old) {
        const meta = tr.getMeta(findKey) as FindMeta | undefined
        if (!meta && !tr.docChanged) return old
        const query = meta?.query ?? old.query
        const caseSensitive = meta?.caseSensitive ?? old.caseSensitive
        if (!query) return { ...empty, caseSensitive }
        const searchAgain = tr.docChanged || query !== old.query || caseSensitive !== old.caseSensitive
        const matches = searchAgain ? findMatches(tr.doc, query, caseSensitive) : old.matches
        const locked = searchAgain ? countLocked(tr.doc, query, caseSensitive) : old.locked
        const wanted = meta?.current ?? (searchAgain ? firstAfter(matches, tr.selection.from) : old.current)
        const current = matches.length ? ((wanted % matches.length) + matches.length) % matches.length : -1
        return { query, caseSensitive, matches, current, locked, decorations: decorate(tr.doc, matches, current) }
      },
    },
    props: { decorations: (state) => findKey.getState(state)!.decorations },
  })

const firstAfter = (matches: Range[], pos: number) => Math.max(0, matches.findIndex((m) => m.from >= pos))

export const setFind = (view: EditorView, meta: FindMeta) => view.dispatch(view.state.tr.setMeta(findKey, meta))

/** Moves to the next (1) or previous (-1) match and selects it. */
export function goToMatch(view: EditorView, step: 1 | -1) {
  const state = findKey.getState(view.state)!
  if (!state.matches.length) return
  const current = state.current + step
  const n = state.matches.length
  const match = state.matches[((current % n) + n) % n]!
  view.dispatch(view.state.tr.setMeta(findKey, { current }).setSelection(TextSelection.create(view.state.doc, match.from, match.to)).scrollIntoView())
}

export function replaceCurrent(view: EditorView, text: string) {
  const state = findKey.getState(view.state)!
  const match = state.matches[state.current]
  if (!match) return
  view.dispatch(replaceIn(view.state, view.state.tr, match, text).setMeta(findKey, { current: state.current }))
}

/** Replaces every match in one step, so that one undo brings all of them back. */
export function replaceAll(view: EditorView, text: string): number {
  const { matches } = findKey.getState(view.state)!
  const tr = view.state.tr
  for (const match of [...matches].reverse()) replaceIn(view.state, tr, match, text)
  if (matches.length) view.dispatch(tr)
  return matches.length
}

function replaceIn(state: EditorState, tr: Transaction, { from, to }: Range, text: string) {
  const marks = state.doc.resolve(from).marksAcross(state.doc.resolve(to)) ?? []
  return text ? tr.replaceWith(from, to, state.schema.text(text, marks)) : tr.delete(from, to)
}
