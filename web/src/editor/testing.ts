// Helpers for the tests in this folder.

import { Editor, type Extensions } from '@tiptap/core'
import type { Node as PmNode } from '@tiptap/pm/model'
import { EditorState } from '@tiptap/pm/state'
import { UndoRedo } from '@tiptap/extensions'
import { afterEach } from 'vitest'
import type { Media } from '../api/types'
import { Behaviour, type EditorUi } from './behaviour'
import type { EditorHost } from './contract'
import { isBlock, scanBlocks } from './blocks'
import { parseStory, writeStory } from './convert'
import { schemaExtensions, storySchema } from './schema'

export const fixtures = Object.fromEntries(
  Object.entries(import.meta.glob<string>('./fixtures/*.html', { query: '?raw', import: 'default', eager: true })).map(([path, text]) => [
    path.replace(/^.*\//, ''),
    text,
  ]),
)

export const load = (content: string) => parseStory(content, storySchema())

/** Writes the story after replacing the node at the top-level index with what fn returns. */
export function edit(content: string, index: number, fn: (node: PmNode) => PmNode | PmNode[]) {
  const story = load(content)
  const nodes = [...story.doc.children]
  nodes.splice(index, 1, ...[fn(nodes[index]!)].flat())
  return writeStory({ doc: story.doc.type.create(null, nodes) }, story)
}

/** The same node, but no longer known to come from the story, so that it is written anew. */
export const fresh = (node: PmNode): PmNode =>
  node.type.create({ ...node.attrs, origin: null }, node.isLeaf ? null : node.content.content.map((n) => (n.isText ? n : fresh(n))), node.marks)

const open: Editor[] = []

// An editor left open reads the page a moment later, when the test's page may be gone.
afterEach(() => {
  for (const editor of open.splice(0)) editor.destroy()
})

/** An editor that is closed after the test. */
export function openEditor(extensions: Extensions) {
  const editor = new Editor({ element: document.createElement('div'), injectCSS: false, extensions })
  open.push(editor)
  return editor
}

/** An editor without React, with the same extensions as the story editor. */
export function makeEditor(content: string, host: Partial<EditorHost> = {}, ui: Partial<EditorUi> = {}) {
  const editor = openEditor([
    ...schemaExtensions,
    UndoRedo,
    Behaviour.configure({
      host: () => ({ canUseImages: true, pickImages: async () => [], uploadImage: async () => Promise.reject(new Error('none')), imageUrl: (s) => s, notify: () => {}, ...host }),
      ui: () => ({ openLink: () => {}, openFind: () => {}, offerEmbed: () => {}, menuKey: () => false, ...ui }),
    }),
  ])
  const story = parseStory(content, editor.schema)
  editor.view.updateState(EditorState.create({ doc: story.doc, plugins: editor.state.plugins }))
  return { editor, content: () => writeStory(editor.state, story) }
}

export const media = (over: Partial<Media> = {}): Media => ({
  id: 'm1',
  profileId: 'p',
  wpId: 0,
  sha256: '',
  fileName: 'a.jpg',
  mime: 'image/jpeg',
  width: 1200,
  height: 800,
  size: 1,
  altText: 'Flooded road',
  caption: 'Water on the main road.',
  credit: 'Photo: A. Rao',
  remoteUrl: '',
  uploadState: 'local',
  createdAt: '',
  ...over,
})

export const blocksOf = (content: string) => scanBlocks(content).filter(isBlock)
