// Pictures being uploaded. While a file is stored, a placeholder is shown in the story. It is a decoration,
// not part of the document, so a story can never be saved with a half-uploaded picture in it.

import type { Editor } from '@tiptap/core'
import { Plugin, PluginKey } from '@tiptap/pm/state'
import { Decoration, DecorationSet } from '@tiptap/pm/view'
import type { EditorHost } from './contract'
import { topBlock } from './commands'
import { imageNode } from './media'

type UploadMeta = { add: { id: number; pos: number; file: File } } | { remove: number }

const uploadKey = new PluginKey<DecorationSet>('uploads')
let uploadCount = 0

function placeholder(file: File) {
  const box = document.createElement('div')
  box.className = 'nd-upload'
  box.setAttribute('role', 'status')
  const img = document.createElement('img')
  img.src = URL.createObjectURL(file)
  img.alt = ''
  img.onload = () => URL.revokeObjectURL(img.src)
  const label = document.createElement('span')
  label.textContent = `Adding ${file.name}…`
  box.append(img, label)
  return box
}

export const uploadsPlugin = () =>
  new Plugin<DecorationSet>({
    key: uploadKey,
    state: {
      init: () => DecorationSet.empty,
      apply(tr, set) {
        set = set.map(tr.mapping, tr.doc)
        const meta = tr.getMeta(uploadKey) as UploadMeta | undefined
        if (meta && 'add' in meta) {
          const { id, pos, file } = meta.add
          return set.add(tr.doc, [Decoration.widget(pos, () => placeholder(file), { id, side: -1 })])
        }
        if (meta && 'remove' in meta) return set.remove(set.find(undefined, undefined, (spec) => spec.id === meta.remove))
        return set
      },
    },
    props: { decorations: (state) => uploadKey.getState(state) },
  })

/** True while a picture is being stored. */
export const isUploading = (editor: Editor) => uploadKey.getState(editor.state)!.find().length > 0

/** A position between top-level blocks near pos: after the block, or before it if pos is at its start. */
function blockBoundary(editor: Editor, pos?: number): number {
  const { doc } = editor.state
  if (pos === undefined) {
    const top = topBlock(editor.state)
    return top ? top.pos + top.node.nodeSize : doc.content.size
  }
  const $pos = doc.resolve(pos)
  if ($pos.depth === 0) return pos
  return $pos.pos === $pos.start(1) ? $pos.before(1) : $pos.after(1)
}

/** Stores the pictures one after the other and puts each into the story when it is stored. */
export async function uploadFiles(editor: Editor, host: EditorHost, files: File[], pos?: number) {
  const pictures = files.filter((f) => f.type.startsWith('image/'))
  if (!host.canUseImages) {
    host.notify('This account cannot add pictures to the site, so the picture was not added.', 'danger')
    return
  }
  if (pictures.length < files.length) host.notify('Only pictures can be added to a story. Other files were left out.', 'info')
  const at = blockBoundary(editor, pos)
  const jobs = pictures.map((file) => {
    const id = ++uploadCount
    editor.view.dispatch(editor.state.tr.setMeta(uploadKey, { add: { id, pos: at, file } }))
    return { id, file }
  })
  for (const { id, file } of jobs) {
    try {
      const media = await host.uploadImage(file)
      if (editor.isDestroyed) return
      const found = uploadKey.getState(editor.state)!.find(undefined, undefined, (spec) => spec.id === id)[0]
      const tr = editor.state.tr.setMeta(uploadKey, { remove: id })
      if (found) tr.insert(blockBoundary(editor, found.from), imageNode(editor.schema, media))
      editor.view.dispatch(tr)
    } catch (error) {
      if (editor.isDestroyed) return
      editor.view.dispatch(editor.state.tr.setMeta(uploadKey, { remove: id }))
      host.notify(`${file.name} was not added: ${error instanceof Error ? error.message : String(error)}`, 'danger')
    }
  }
}
