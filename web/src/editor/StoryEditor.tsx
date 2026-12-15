import { Dropcursor, Gapcursor, Placeholder, UndoRedo } from '@tiptap/extensions'
import { EditorContent, useEditor } from '@tiptap/react'
import { useImperativeHandle, useMemo, useRef, useState, type MouseEvent } from 'react'
import type { Media } from '../api/types'
import { Behaviour, MenuKeys, type EditorUi } from './behaviour'
import { insertBlock } from './commands'
import type { StoryEditorProps } from './contract'
import { parseStory, writeStory, type Story } from './convert'
import { FindBar } from './FindBar'
import { Instructions } from './instructions'
import type { Actions } from './items'
import { galleryNode, imageNode } from './media'
import { BubbleBar, EmbedDialog, EmbedOffer, GalleryBar, ImagePanel, LinkForm, SlashMenu } from './Panels'
import { schemaExtensions } from './schema'
import { reveal } from './reveal'
import { useUiState } from './state'
import * as suggest from './suggest'
import { Toolbar } from './Toolbar'
import './editor.css'

/** The story editor. A new loadKey starts it again with the content, with a fresh undo history. */
export function StoryEditor(props: StoryEditorProps) {
  return <Editor key={props.loadKey} {...props} />
}

function Editor({ content, onChange, host, ref, readOnly = false, lang, placeholder = 'Write the story…' }: StoryEditorProps) {
  const hostRef = useRef(host)
  hostRef.current = host
  const onChangeRef = useRef(onChange)
  onChangeRef.current = onChange
  const story = useRef<Story | null>(null)
  const menuKeys = useRef<((e: KeyboardEvent) => boolean) | null>(null)
  const [panel, setPanel] = useState<'link' | 'embed' | null>(null)
  const [finding, setFinding] = useState(false)
  const [offer, setOffer] = useState<{ pos: number; url: string } | null>(null)

  const ui: EditorUi = {
    openLink: () => setPanel('link'),
    openFind: () => setFinding(true),
    offerEmbed: (pos, url) => setOffer({ pos, url }),
    menuKey: (e) => menuKeys.current?.(e) ?? false,
  }
  const uiRef = useRef(ui)
  uiRef.current = ui

  const extensions = useMemo(
    () => [
      ...schemaExtensions,
      UndoRedo,
      Dropcursor.configure({ class: 'nd-dropcursor', width: 3 }),
      Gapcursor,
      Placeholder.configure({ placeholder: ({ editor: e }) => (e.isEmpty ? placeholder : ''), showOnlyCurrent: false }),
      MenuKeys.configure({ ui: () => uiRef.current }),
      Behaviour.configure({ host: () => hostRef.current, ui: () => uiRef.current }),
      suggest.Suggestions,
      Instructions,
    ],
    [placeholder],
  )
  const editor = useEditor({
    extensions,
    injectCSS: false,
    editable: !readOnly,
    editorProps: {
      attributes: { class: 'nd-story', lang: lang ?? '', spellcheck: 'true', 'aria-label': 'Story text', 'aria-multiline': 'true', role: 'textbox' },
    },
    onBeforeCreate: ({ editor: e }) => {
      story.current = parseStory(content, e.schema)
      // Tiptap takes a ready document, though its type only names JSON and HTML.
      e.options.content = story.current.doc as never
    },
    onUpdate: () => {
      setOffer(null)
      onChangeRef.current()
    },
  })
  const state = useUiState(editor)

  const actions: Actions = {
    editor,
    canUseImages: host.canUseImages && !readOnly,
    addImage: async () => {
      const [media] = await hostRef.current.pickImages({ multiple: false })
      if (media) insertBlock(editor, imageNode(editor.schema, media))
    },
    addGallery: async () => {
      const items = await hostRef.current.pickImages({ multiple: true })
      if (items.length) insertBlock(editor, galleryNode(editor.schema, items))
    },
    openEmbed: () => setPanel('embed'),
  }

  useImperativeHandle(
    ref,
    () => ({
      getContent: () => writeStory(editor.state, story.current!),
      isComposing: () => editor.view.composing,
      focus: () => editor.commands.focus(),
      insertImages: (items: Media[]) => insertBlock(editor, items.map((m) => imageNode(editor.schema, m))),
      openFind: () => setFinding(true),
      reveal: (target) => reveal(editor.view, target),
      ai: {
        readBlocks: () => suggest.readBlocks(editor.view),
        show: (items) => suggest.showSuggestions(editor.view, items),
        outdated: (ids) => suggest.outdatedSuggestions(editor.state, ids),
        apply: (changes) => suggest.applySuggestions(editor.view, changes),
        drop: (ids) => suggest.dropSuggestions(editor.view, ids),
        clear: () => suggest.clearSuggestions(editor.view),
        focus: (id) => suggest.focusSuggestion(editor.view, id),
        selection: () => suggest.selectionForRewrite(editor.view),
        story: () => suggest.storyForRewrite(editor.view),
        replace: (source, text) => suggest.replaceForRewrite(editor.view, source, text),
        forget: () => suggest.clearTarget(editor.view),
      },
    }),
    [editor],
  )

  /** A click below the last block gives a paragraph to type in, if there is none. */
  const clickBelow = (e: MouseEvent) => {
    if (readOnly || e.target !== e.currentTarget) return
    const last = editor.state.doc.lastChild
    if (last?.type.name !== 'paragraph' || last.content.size) {
      editor.chain().insertContentAt(editor.state.doc.content.size, { type: 'paragraph' }).run()
    }
    editor.commands.focus('end')
    e.preventDefault()
  }

  const composing = editor.view.composing
  return (
    <div className="nd-editor rounded-lg border border-line bg-surface">
      {!readOnly && <Toolbar editor={editor} ui={state} actions={actions} openLink={() => setPanel('link')} openFind={() => setFinding(true)} />}
      {finding && <FindBar editor={editor} onClose={() => setFinding(false)} />}
      <div className="nd-page px-4 pt-6 pb-24 sm:px-8" onMouseDown={clickBelow}>
        <EditorContent editor={editor} />
      </div>
      {!readOnly && !composing && (
        <>
          {state.textSelected && !panel && <BubbleBar editor={editor} ui={state} openLink={() => setPanel('link')} />}
          {panel === 'link' && <LinkForm editor={editor} onClose={() => setPanel(null)} notify={host.notify} />}
          {panel === 'embed' && <EmbedDialog editor={editor} onClose={() => setPanel(null)} />}
          {state.slash && <SlashMenu editor={editor} query={state.slash.query} actions={actions} keys={menuKeys} />}
          {state.imagePos !== null && !panel && <ImagePanel editor={editor} pos={state.imagePos} inGallery={state.galleryPos !== null} host={host} />}
          {state.galleryPos !== null && state.imagePos === null && <GalleryBar editor={editor} pos={state.galleryPos} host={host} />}
          {offer && <EmbedOffer editor={editor} pos={offer.pos} url={offer.url} onClose={() => setOffer(null)} />}
        </>
      )}
    </div>
  )
}
