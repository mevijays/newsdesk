// Takes the writer to one place in the story, for the pre-publish checklist's Fix buttons.

import type { Node as PmNode } from '@tiptap/pm/model'
import { NodeSelection, TextSelection, type Selection } from '@tiptap/pm/state'
import type { EditorView } from '@tiptap/pm/view'
import type { RevealTarget } from './contract'
import { wpOf } from './convert'
import { findMatches } from './find'

/** The address of a linked text, '' for a link without one, null for text that is not a link. */
function hrefOf(node: PmNode): string | null {
  const link = node.marks.find((m) => m.type.name === 'link')
  return link ? String(link.attrs.html?.href ?? '').trim() : null
}

function locate(doc: PmNode, target: RevealTarget): Selection | null {
  let found: Selection | null = null
  switch (target.kind) {
    case 'image': {
      let first: number | null = null
      doc.descendants((node, pos) => {
        if (found || node.type.name !== 'image') return !found
        const img = wpOf(node)?.parts?.img
        if ((img?.src ?? '') !== target.src) return false
        first ??= pos
        if (!img?.alt?.trim()) found = NodeSelection.create(doc, pos)
        return false
      })
      return found ?? (first === null ? null : NodeSelection.create(doc, first))
    }
    case 'link': {
      doc.descendants((node, pos) => {
        if (found) return false
        if (node.isText && hrefOf(node) === target.href) found = TextSelection.create(doc, pos, pos + node.nodeSize)
        return true
      })
      return found
    }
    case 'heading': {
      let n = 0
      doc.descendants((node, pos) => {
        if (found) return false
        if (node.type.name === 'heading' && !node.textContent.trim() && n++ === target.index) found = TextSelection.create(doc, pos + 1)
        return node.type.name !== 'heading'
      })
      return found
    }
    case 'text': {
      const [m] = findMatches(doc, target.find, true)
      return m ? TextSelection.create(doc, m.from, m.to) : null
    }
  }
}

/** Selects the target and scrolls to it. Returns false when it is not in the editable text, such as in a locked block. */
export function reveal(view: EditorView, target: RevealTarget): boolean {
  const selection = locate(view.state.doc, target)
  view.focus()
  if (!selection) return false
  view.dispatch(view.state.tr.setSelection(selection).scrollIntoView())
  return true
}
