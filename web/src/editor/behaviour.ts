// Keyboard, typing shortcuts, paste, drop and the node views, as one Tiptap extension.

import { Extension, InputRule, textblockTypeInputRule, wrappingInputRule, type Editor } from '@tiptap/core'
import { DOMSerializer, Fragment, Slice, type Node as PmNode } from '@tiptap/pm/model'
import { Plugin, TextSelection } from '@tiptap/pm/state'
import type { EditorView } from '@tiptap/pm/view'
import { classicToBlocks, pastedHtml, pastedText } from './clean'
import { moveBlock, paragraphAfter, removeBlock, setKind, setLink, topBlock, type BlockKind } from './commands'
import type { EditorHost } from './contract'
import type { Origin } from './convert'
import { findPlugin } from './find'
import { isWebAddress } from './html'
import { providerOf } from './media'
import { uploadFiles, uploadsPlugin } from './uploads'
import { embedView, imageView, lockedView } from './views'

export interface EditorUi {
  openLink: () => void
  openFind: () => void
  /** A web address that could be an embed was pasted into the empty paragraph at pos. */
  offerEmbed: (pos: number, url: string) => void
  /** Keys for the "/" menu while it is open. True if the menu used the key. */
  menuKey: (event: KeyboardEvent) => boolean
}

interface Options {
  host: () => EditorHost
  ui: () => EditorUi
}

/** Only in a paragraph: "## " in an image caption must not turn the image into a heading. */
const inParagraph = (rule: InputRule) =>
  new InputRule({
    find: rule.find,
    handler: (props) => (props.state.doc.resolve(props.range.from).parent.type.name === 'paragraph' ? rule.handler(props) : null),
  })

/** Converts a classic-text block into blocks, as one step that undo reverses. */
export function convertClassic(editor: Editor, pos: number) {
  const node = editor.state.doc.nodeAt(pos)
  if (!node || node.type.name !== 'locked') return
  const blocks = classicToBlocks((node.attrs.origin as Origin).source, editor.schema)
  if (!blocks.length) blocks.push(editor.schema.nodes.paragraph!.create())
  editor.view.dispatch(editor.state.tr.replaceWith(pos, pos + node.nodeSize, blocks))
}

/** The last copy from this page, so that pasting it back keeps the blocks exactly. */
let lastCopy: { token: string; slice: Slice } | null = null

function insertNodes(view: EditorView, nodes: PmNode[], at?: { from: number; to: number }) {
  const { state } = view
  const range = at ?? state.selection
  const $from = state.doc.resolve(range.from)
  const parent = $from.parent
  const { schema } = state
  let slice: Slice
  if (parent.type.name === 'preformatted') {
    const text = nodes.map((n) => n.textContent).join('\n')
    slice = new Slice(Fragment.from(text ? schema.text(text) : []), 0, 0)
  } else if (parent.type.name !== 'paragraph') {
    // Captions, headings and table cells take text only.
    const inline: PmNode[] = []
    const separator = parent.type.name === 'heading' ? schema.text(' ') : schema.nodes.hardBreak!.create()
    const add = (n: PmNode) => (n.isTextblock ? (inline.length && inline.push(separator), n.forEach((c) => inline.push(c))) : n.forEach(add))
    nodes.forEach(add)
    slice = new Slice(Fragment.from(inline), 0, 0)
  } else {
    // Pasted paragraphs join the text around the cursor; a heading, list or table stays a block of its own.
    const open = (node: PmNode | undefined) => (node?.type.name === 'paragraph' ? 1 : 0)
    slice = new Slice(Fragment.from(nodes), open(nodes[0]), open(nodes.at(-1)))
  }
  const tr = state.tr
  if (at) tr.setSelection(TextSelection.create(tr.doc, at.from, at.to))
  view.dispatch(tr.replaceSelection(slice).scrollIntoView())
}

/** Gives the "/" menu the keys it uses before any shortcut, Enter included. */
export const MenuKeys = Extension.create<Pick<Options, 'ui'>>({
  name: 'menuKeys',
  priority: 10000,
  addProseMirrorPlugins() {
    const { ui } = this.options
    return [new Plugin({ props: { handleKeyDown: (_view, event) => ui().menuKey(event) } })]
  },
})

export const Behaviour = Extension.create<Options>({
  name: 'newsdesk',
  addOptions: () => ({ host: () => ({}) as EditorHost, ui: () => ({}) as EditorUi }),

  addKeyboardShortcuts() {
    const editor = this.editor
    const ui = () => this.options.ui()
    const kind = (k: BlockKind) => () => setKind(editor, k)
    return {
      'Mod-k': () => (ui().openLink(), true),
      'Mod-f': () => (ui().openFind(), true),
      'Mod-b': () => editor.commands.toggleMark('bold'),
      'Mod-i': () => editor.commands.toggleMark('italic'),
      'Mod-Shift-x': () => editor.commands.toggleMark('strike'),
      'Mod-e': () => editor.commands.toggleMark('code'),
      'Mod-,': () => editor.commands.toggleMark('subscript'),
      'Mod-.': () => editor.commands.toggleMark('superscript'),
      'Mod-Alt-0': kind('paragraph'),
      'Mod-Alt-2': kind('heading2'),
      'Mod-Alt-3': kind('heading3'),
      'Mod-Alt-4': kind('heading4'),
      'Mod-Shift-7': kind('orderedList'),
      'Mod-Shift-8': kind('bulletList'),
      'Mod-Shift-9': kind('quote'),
      'Alt-Shift-ArrowUp': () => moveBlock(editor, -1),
      'Alt-Shift-ArrowDown': () => moveBlock(editor, 1),
      Tab: () => editor.commands.sinkListItem('listItem'),
      'Shift-Tab': () => editor.commands.liftListItem('listItem'),
      Enter: () => enter(editor),
      'Mod-Enter': () => {
        const top = topBlock(editor.state)
        return !!top && editor.state.selection.$from.parent.type.name !== 'paragraph' && paragraphAfter(editor, top.pos)
      },
    }
  },

  addInputRules() {
    const { nodes } = this.editor.schema
    const quote = new InputRule({
      find: /^>\s$/,
      handler: ({ state, range }) => {
        const $from = state.doc.resolve(range.from)
        if ($from.depth !== 1) return null
        const paragraph = $from.parent.cut(range.to - $from.start())
        state.tr.replaceWith($from.before(), $from.after(), nodes.quote!.create(null, [paragraph, nodes.caption!.create()]))
        state.tr.setSelection(TextSelection.create(state.tr.doc, $from.before() + 2))
      },
    })
    return [
      wrappingInputRule({ find: /^\s*([-+*])\s$/, type: nodes.bulletList! }),
      wrappingInputRule({ find: /^(\d+)\.\s$/, type: nodes.orderedList! }),
      textblockTypeInputRule({ find: /^(#{2,4})\s$/, type: nodes.heading!, getAttributes: (m) => ({ level: m[1]!.length }) }),
      textblockTypeInputRule({ find: /^```$/, type: nodes.preformatted!, getAttributes: () => ({ kind: 'code' }) }),
      quote,
    ].map(inParagraph)
  },

  addProseMirrorPlugins() {
    const editor = this.editor
    const host = () => this.options.host()
    const ui = () => this.options.ui()
    const actions = {
      move: (pos: number, direction: -1 | 1) => moveBlock(editor, direction, pos),
      remove: (pos: number) => removeBlock(editor, pos),
      convert: (pos: number) => convertClassic(editor, pos),
    }
    const base = DOMSerializer.fromSchema(editor.schema)
    let plainPaste = false

    const clipboard = new Plugin({
      props: {
        nodeViews: {
          image: (node) => imageView(node, host),
          embed: (node) => embedView(node),
          locked: (node, view, getPos) => lockedView(node, view, getPos, host, actions),
        },
        handleKeyDown(_view, event) {
          plainPaste = (event.metaKey || event.ctrlKey) && event.shiftKey && event.key.toLowerCase() === 'v'
          return false
        },
        transformCopied(slice) {
          lastCopy = { token: Math.random().toString(36).slice(2), slice }
          return slice
        },
        // Marks the copied HTML so that pasting it here again can be recognised.
        clipboardSerializer: Object.assign(Object.create(base) as DOMSerializer, {
          serializeFragment(fragment: Fragment, options?: { document?: Document }) {
            const dom = base.serializeFragment(fragment, options)
            const doc = options?.document ?? document
            const marker = doc.createElement('span')
            marker.setAttribute('data-nd-copy', lastCopy?.token ?? '')
            dom.insertBefore(marker, dom.firstChild)
            return dom
          },
        }),
        handlePaste(view, event) {
          const data = event.clipboardData
          const plain = plainPaste
          plainPaste = false
          if (!data) return false
          const html = data.getData('text/html')
          if (lastCopy && html.includes(`data-nd-copy="${lastCopy.token}"`)) {
            view.dispatch(view.state.tr.replaceSelection(lastCopy.slice).scrollIntoView())
            return true
          }
          const files = [...data.files]
          if (files.length && !files.some((f) => !f.type.startsWith('image/')) && !data.getData('text/plain')) {
            void uploadFiles(editor, host(), files)
            return true
          }
          const text = data.getData('text/plain')
          const url = text.trim()
          if (isWebAddress(url)) return pasteAddress(view, url)
          if (html && !plain) {
            const { nodes, dropped } = pastedHtml(html, view.state.schema)
            if (dropped) host().notify(`Pictures and other media in the pasted text were left out (${dropped}). Add pictures with the Image button.`, 'info')
            insertNodes(view, nodes)
          } else {
            insertNodes(view, pastedText(text, view.state.schema))
          }
          return true
        },
        handleDrop(view, event, _slice, moved) {
          if (moved || !event.dataTransfer) return false
          const pos = view.posAtCoords({ left: event.clientX, top: event.clientY })?.pos
          const files = [...event.dataTransfer.files]
          if (pos === undefined) return false
          event.preventDefault()
          if (files.length) {
            void uploadFiles(editor, host(), files, pos)
            return true
          }
          const html = event.dataTransfer.getData('text/html')
          const text = event.dataTransfer.getData('text/plain')
          const nodes = html ? pastedHtml(html, view.state.schema).nodes : pastedText(text, view.state.schema)
          insertNodes(view, nodes, { from: pos, to: pos })
          return true
        },
      },
    })

    function pasteAddress(view: EditorView, url: string) {
      const { state } = view
      const { empty, $from, from, to } = state.selection
      if (!empty && $from.sameParent(state.selection.$to)) {
        setLink(editor, url, false, { from, to })
        return true
      }
      const offer = $from.depth === 1 && $from.parent.type.name === 'paragraph' && !$from.parent.content.size && providerOf(url)
      setLink(editor, url, false, { from, to })
      if (offer) ui().offerEmbed($from.before(), url)
      return true
    }

    return [clipboard, findPlugin(), uploadsPlugin()]
  },
})

function enter(editor: Editor): boolean {
  const { state } = editor
  const { $from, empty } = state.selection
  if (!empty || $from.depth === 0) return false
  const parent = $from.parent
  const container = $from.depth > 1 ? $from.node(-1) : null
  const name = parent.type.name
  if (name === 'caption') return paragraphAfter(editor, $from.before($from.depth - 1))
  if (name === 'image' || name === 'embed') {
    const inGallery = container?.type.name === 'gallery'
    return paragraphAfter(editor, inGallery ? $from.before($from.depth - 1) : $from.before())
  }
  if (name === 'paragraph' && container?.type.name === 'pullquote') {
    const caption = $from.after() + 1
    editor.view.dispatch(state.tr.setSelection(TextSelection.create(state.doc, caption)))
    return true
  }
  // An empty last paragraph in a quote leaves the quote.
  if (name === 'paragraph' && container?.type.name === 'quote' && !parent.content.size && $from.indexAfter(-1) === container.childCount - 1 && container.childCount > 2) {
    const quoteEnd = $from.after(-1)
    const tr = state.tr.delete($from.before(), $from.after())
    const at = quoteEnd - parent.nodeSize
    tr.insert(at, state.schema.nodes.paragraph!.create())
    editor.view.dispatch(tr.setSelection(TextSelection.create(tr.doc, at + 1)).scrollIntoView())
    return true
  }
  if (name === 'preformatted') {
    // Enter on an empty last line leaves the block.
    const atEnd = $from.parentOffset === parent.content.size
    if (atEnd && parent.textContent.endsWith('\n')) {
      const tr = state.tr.delete($from.pos - 1, $from.pos)
      const after = $from.after() - 1
      tr.insert(after, state.schema.nodes.paragraph!.create())
      editor.view.dispatch(tr.setSelection(TextSelection.create(tr.doc, after + 1)).scrollIntoView())
      return true
    }
    editor.view.dispatch(state.tr.insertText('\n').scrollIntoView())
    return true
  }
  return false
}
