// The contract between the editor (src/editor) and the screens that use it.
// The editor knows nothing about the API, routing or profiles.
// src/editor/index.ts exports StoryEditor, renderStory, plainText, storyStats and these types.

import type { Ref } from 'react'
import type { Media } from '../api/types'

export interface StoryEditorProps {
  /** Block markup. Read on mount and again only when loadKey changes. */
  content: string
  loadKey: string
  /** Called after every change of the document. Must stay cheap: take the text later with getContent. */
  onChange: () => void
  host: EditorHost
  ref?: Ref<EditorHandle>
  readOnly?: boolean
  /** Language tag for the browser's spell checker, such as "hi" or "en". */
  lang?: string
  placeholder?: string
}

export interface EditorHandle {
  /** Block markup. Without changes by the user it equals the content that was loaded, byte for byte. */
  getContent: () => string
  /** True while a Hindi or other keyboard is composing a word. Do not save or reload then. */
  isComposing: () => boolean
  focus: () => void
  insertImages: (items: Media[]) => void
  openFind: () => void
}

/** What the editor needs from the screen around it. */
export interface EditorHost {
  /** Opens the image library. Resolves to [] when closed. */
  pickImages: (options: { multiple: boolean }) => Promise<Media[]>
  /** Stores a pasted or dropped file. Rejects with an Error whose message can be shown. */
  uploadImage: (file: File) => Promise<Media>
  /** False hides image buttons; pasting an image then shows why it is not possible. */
  canUseImages: boolean
  /** Address to display for an src found in block markup: newsdesk-media://ID, or an image on the site. */
  imageUrl: (src: string) => string
  notify: (message: string, tone?: 'info' | 'danger') => void
}

export interface StoryStats {
  words: number
  characters: number
  /** At least 1 when there is any text. */
  readingMinutes: number
}

/** Safe HTML for previews and comparisons: no scripts, event handlers, forms or frames. Embeds become a labelled link. */
export type RenderStory = (content: string, imageUrl: (src: string) => string) => string
export type PlainText = (content: string) => string
export type StoryStatsOf = (content: string) => StoryStats
