// Shows template instructions ([[...]]) as instructions, and selects one whole on a click, so that
// typing replaces it. Only the view changes: the text stays plain text in the document.

import { Extension } from '@tiptap/core'
import type { Node as PmNode } from '@tiptap/pm/model'
import { Plugin, PluginKey, TextSelection } from '@tiptap/pm/state'
import { Decoration, DecorationSet } from '@tiptap/pm/view'
import type { Range } from './find'
import { INSTRUCTION } from './instructionText'

const key = new PluginKey<DecorationSet>('template-instructions')

/** Instructions inside one text node. One that crosses formatting is not marked, only found by the checklist. */
export function instructionRanges(doc: PmNode): Range[] {
  const found: Range[] = []
  doc.descendants((node, pos) => {
    if (!node.isText) return true
    for (const m of node.text!.matchAll(INSTRUCTION)) found.push({ from: pos + m.index, to: pos + m.index + m[0].length })
    return false
  })
  return found
}

const decorate = (doc: PmNode) =>
  DecorationSet.create(
    doc,
    instructionRanges(doc).map((r) => Decoration.inline(r.from, r.to, { class: 'nd-instruction', title: 'Template instruction: replace it with your text' })),
  )

export const Instructions = Extension.create({
  name: 'templateInstructions',
  addProseMirrorPlugins: () => [
    new Plugin<DecorationSet>({
      key,
      state: {
        init: (_, state) => decorate(state.doc),
        apply: (tr, old) => (tr.docChanged ? decorate(tr.doc) : old),
      },
      props: {
        decorations: (state) => key.getState(state),
        handleClick: (view, pos) => {
          if (!view.editable || !view.state.selection.empty) return false
          const hit = key.getState(view.state)?.find(pos, pos).find((d) => d.from < pos && pos < d.to)
          if (!hit) return false
          view.dispatch(view.state.tr.setSelection(TextSelection.create(view.state.doc, hit.from, hit.to)))
          return true
        },
      },
    }),
  ],
})
