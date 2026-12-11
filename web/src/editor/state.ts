// What the toolbar and panels need to know about the editor, read once per change.

import type { Editor } from '@tiptap/core'
import { CellSelection } from '@tiptap/pm/tables'
import { NodeSelection } from '@tiptap/pm/state'
import { redoDepth, undoDepth } from '@tiptap/pm/history'
import { useEditorState } from '@tiptap/react'
import { currentKind, isMarkActive, linkAt, type BlockKind, type TextAlign } from './commands'
import { alignOf } from './schema'

export const MARKS = ['bold', 'italic', 'strike', 'code', 'subscript', 'superscript'] as const

export interface UiState {
  kind: BlockKind | null
  marks: Record<(typeof MARKS)[number], boolean>
  href: string | null
  align: TextAlign
  /** The selection is text, not a block, and not empty. */
  textSelected: boolean
  inTable: boolean
  /** Position of the selected image, or of the image whose caption has the cursor. */
  imagePos: number | null
  galleryPos: number | null
  canUndo: boolean
  canRedo: boolean
  /** The "/" query, while a paragraph holds only "/" and some letters. */
  slash: { query: string; pos: number } | null
}

function read(editor: Editor): UiState {
  const { state } = editor
  const { selection } = state
  const { $from } = selection
  let imagePos: number | null = null
  let galleryPos: number | null = null
  if (selection instanceof NodeSelection && selection.node.type.name === 'image') imagePos = selection.from
  for (let d = $from.depth; d > 0; d--) {
    const name = $from.node(d).type.name
    if (name === 'image' && imagePos === null) imagePos = $from.before(d)
    if (name === 'gallery') galleryPos = $from.before(d)
  }
  if (imagePos !== null && state.doc.resolve(imagePos).parent.type.name === 'gallery') galleryPos = state.doc.resolve(imagePos).before()
  const text = $from.parent.textContent
  const slash =
    selection.empty && $from.depth === 1 && $from.parent.type.name === 'paragraph' && /^\/[\p{L}\p{N} ]{0,20}$/u.test(text) && $from.parentOffset === text.length
      ? { query: text.slice(1).trim().toLowerCase(), pos: $from.before() }
      : null
  return {
    kind: currentKind(state),
    marks: Object.fromEntries(MARKS.map((m) => [m, isMarkActive(state, m)])) as UiState['marks'],
    href: (linkAt(state)?.attrs.html?.href as string | undefined) ?? null,
    align: /^(paragraph|heading)$/.test($from.parent.type.name) ? (alignOf($from.parent) as TextAlign) : '',
    textSelected: !selection.empty && !(selection instanceof NodeSelection) && !(selection instanceof CellSelection),
    inTable: $from.depth > 2 && ['tableCell', 'tableHeader'].includes($from.parent.type.name),
    imagePos,
    galleryPos,
    canUndo: undoDepth(state) > 0,
    canRedo: redoDepth(state) > 0,
    slash,
  }
}

const same = (a: UiState, b: UiState | null) => JSON.stringify(a) === JSON.stringify(b)

export const useUiState = (editor: Editor) => useEditorState({ editor, selector: ({ editor: e }) => read(e), equalityFn: same })
