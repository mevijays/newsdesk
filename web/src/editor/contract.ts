// The contract between the editor (src/editor) and the screens that use it.
// The editor knows nothing about the API, routing or profiles.
// src/editor/index.ts exports StoryEditor, renderStory, plainText, storyStats and these types.

import type { Ref } from 'react'
import type { Media } from '../api/types'
import type { AIBlock, RewriteSource, SuggestionChange, SuggestionMark } from './suggest'

export type { AIBlock, RewriteSource, SuggestionChange, SuggestionMark }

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
  /** Selects a place for the writer to fix, scrolls to it and focuses the editor. False when it is not found. */
  reveal: (target: RevealTarget) => boolean
  ai: EditorAI
}

/** A place in the story, found by what it contains: the first image with this src and no description, the first link with this address ('' for none), the nth empty heading, or text. */
export type RevealTarget =
  | { kind: 'image'; src: string }
  | { kind: 'link'; href: string }
  | { kind: 'heading'; index: number }
  | { kind: 'text'; find: string }

/** What AI review and rewrite need from the editor. Nothing changes the text except apply and replace. */
export interface EditorAI {
  /** The text blocks with words, keyed. The keys follow later edits until the next read. */
  readBlocks: () => AIBlock[]
  /** Highlights suggestions; returns the ids whose text is no longer there. */
  show: (items: SuggestionMark[]) => string[]
  /** Of these ids, those whose highlighted text was changed or removed since. */
  outdated: (ids: string[]) => string[]
  /** Applies those still in place, in one undoable step. Returns the ids applied. */
  apply: (changes: SuggestionChange[]) => string[]
  drop: (ids: string[]) => void
  clear: () => void
  /** Shows a suggestion as the current one; null for none. */
  focus: (id: string | null) => void
  /** The selection as text to rewrite, or null when no text is selected. */
  selection: () => RewriteSource | null
  story: () => RewriteSource | null
  /** Replaces what source came from, if it is unchanged, in one undoable step. */
  replace: (source: RewriteSource, text: string) => boolean
  forget: () => void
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
