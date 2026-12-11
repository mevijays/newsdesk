// The blocks a writer can choose, shared by the toolbar and the "/" menu.

import type { Editor } from '@tiptap/core'
import type { Schema } from '@tiptap/pm/model'
import { insertBlock, setKind, type BlockKind } from './commands'

export interface Actions {
  editor: Editor
  canUseImages: boolean
  addImage: () => void
  addGallery: () => void
  openEmbed: () => void
}

export interface Item {
  label: string
  icon: string
  keywords: string
  /** Hidden when the account cannot add pictures. */
  images?: boolean
  run: (a: Actions) => void
}

const kind = (label: string, icon: string, k: BlockKind, keywords = ''): Item => ({ label, icon, keywords, run: (a) => setKind(a.editor, k) })

export const BLOCK_ITEMS: Item[] = [
  kind('Paragraph', 'paragraph', 'paragraph', 'text'),
  kind('Heading 2', 'header', 'heading2', 'title subheading h2'),
  kind('Heading 3', 'header', 'heading3', 'title subheading h3'),
  kind('Heading 4', 'header', 'heading4', 'title subheading h4'),
  kind('Bulleted list', 'list-ul', 'bulletList', 'unordered points'),
  kind('Numbered list', 'list-ol', 'orderedList', 'ordered steps'),
  kind('Quote', 'quote-left', 'quote', 'blockquote citation'),
  kind('Pullquote', 'quote-right', 'pullquote', 'highlight'),
  kind('Code', 'code', 'code', 'preformatted'),
]

export function tableNode(schema: Schema) {
  const { tableHeader, tableCell, tableRow, table, tableBlock, caption } = schema.nodes
  const row = (cell: typeof tableCell, section: string) => tableRow!.create({ section }, [0, 1].map(() => cell!.create()))
  return tableBlock!.create(null, [table!.create(null, [row(tableHeader, 'head'), row(tableCell, 'body'), row(tableCell, 'body')]), caption!.create()])
}

export const INSERT_ITEMS: Item[] = [
  { label: 'Image', icon: 'picture-o', keywords: 'photo picture', images: true, run: (a) => a.addImage() },
  { label: 'Gallery', icon: 'th-large', keywords: 'photos pictures', images: true, run: (a) => a.addGallery() },
  { label: 'Table', icon: 'table', keywords: 'grid rows columns', run: (a) => insertBlock(a.editor, tableNode(a.editor.schema)) },
  { label: 'Embed', icon: 'youtube-play', keywords: 'youtube video x twitter instagram facebook social', run: (a) => a.openEmbed() },
  { label: 'Separator', icon: 'minus', keywords: 'line divider hr', run: (a) => insertBlock(a.editor, a.editor.schema.nodes.separator!.create()) },
  { label: 'Read more', icon: 'ellipsis-h', keywords: 'more break teaser', run: (a) => insertBlock(a.editor, a.editor.schema.nodes.more!.create()) },
]
