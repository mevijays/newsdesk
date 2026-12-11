// How images, embeds and locked blocks look while editing. Built with DOM calls: no HTML from the story is
// ever parsed into the page except a locked block's preview, and that is sanitised first.

import type { Node as PmNode } from '@tiptap/pm/model'
import type { EditorView, NodeView } from '@tiptap/pm/view'
import type { EditorHost } from './contract'
import { jsonOf, wpOf, type Origin } from './convert'
import { imageAlign, imageWidth, needsPlugin, providerName } from './media'
import { renderStory } from './render'

export interface ViewActions {
  move: (pos: number, direction: -1 | 1) => void
  remove: (pos: number) => void
  convert: (pos: number) => void
}

const el = <K extends keyof HTMLElementTagNameMap>(tag: K, className = '', text = '') => {
  const node = document.createElement(tag)
  if (className) node.className = className
  if (text) node.textContent = text
  return node
}

function icon(name: string) {
  const i = el('i', `fa fa-fw fa-${name}`)
  i.setAttribute('aria-hidden', 'true')
  return i
}

export function imageView(node: PmNode, host: () => EditorHost): NodeView {
  const dom = el('figure', 'nd-image')
  const frame = el('div', 'nd-image-frame')
  frame.contentEditable = 'false'
  const img = el('img')
  img.draggable = false
  const missing = el('span', 'nd-image-missing', 'Picture not available')
  const contentDOM = el('figcaption', 'nd-caption')
  frame.append(img, missing)
  dom.append(frame, contentDOM)
  img.onerror = () => dom.classList.add('is-missing')
  img.onload = () => dom.classList.remove('is-missing')

  const show = (n: PmNode) => {
    const attrs = wpOf(n)?.parts?.img ?? {}
    const src = host().imageUrl(attrs.src ?? '')
    if (img.getAttribute('src') !== src) img.src = src
    img.alt = attrs.alt ?? ''
    dom.dataset.align = imageAlign(n)
    const width = imageWidth(n)
    img.style.width = width ? `${width}px` : ''
    dom.classList.toggle('needs-alt', !attrs.alt)
  }
  show(node)
  return {
    dom,
    contentDOM,
    update: (n) => n.type === node.type && (show(n), true),
    selectNode: () => dom.classList.add('is-selected'),
    deselectNode: () => dom.classList.remove('is-selected'),
    ignoreMutation: (m) => !contentDOM.contains(m.target),
  }
}

export function embedView(node: PmNode): NodeView {
  const dom = el('figure', 'nd-embed')
  const card = el('div', 'nd-embed-card')
  card.contentEditable = 'false'
  const contentDOM = el('figcaption', 'nd-caption')
  dom.append(card, contentDOM)
  const show = (n: PmNode) => {
    const { url, providerNameSlug } = jsonOf(n)
    const title = el('strong', '', `${providerName(providerNameSlug)} embed`)
    const address = el('span', 'nd-embed-url', String(url ?? ''))
    const note = needsPlugin(String(url)) ? el('span', 'nd-embed-note', 'The site shows this as a link unless it has a plugin for it.') : ''
    card.replaceChildren(icon(providerNameSlug === 'youtube' ? 'youtube-play' : 'share-square-o'), title, address, note)
  }
  show(node)
  return {
    dom,
    contentDOM,
    update: (n) => n.type === node.type && (show(n), true),
    selectNode: () => dom.classList.add('is-selected'),
    deselectNode: () => dom.classList.remove('is-selected'),
    ignoreMutation: (m) => !contentDOM.contains(m.target),
  }
}

const NAMES: Record<string, string> = {
  columns: 'Columns',
  group: 'Group',
  html: 'Custom HTML',
  shortcode: 'Shortcode',
  cover: 'Cover',
  buttons: 'Buttons',
  'media-text': 'Media and text',
  freeform: 'Classic text',
}

export function lockedLabel(node: PmNode): string {
  const name = node.attrs.name as string
  if (!name) return node.attrs.classic ? 'Classic text' : 'HTML between blocks'
  if (name.includes('/')) return `Plugin block: ${name}`
  return NAMES[name] ?? `${name[0]!.toUpperCase()}${name.slice(1).replace(/-/g, ' ')} block`
}

/** How much of a long block the preview shows. */
const PREVIEW_LIMIT = 20000

export function lockedView(node: PmNode, view: EditorView, getPos: () => number | undefined, host: () => EditorHost, actions: ViewActions): NodeView {
  const dom = el('div', 'nd-locked')
  dom.contentEditable = 'false'
  const head = el('div', 'nd-locked-head')
  const label = el('span', 'nd-locked-label')
  label.append(icon(node.attrs.classic ? 'file-text-o' : 'lock'), lockedLabel(node))
  const tools = el('span', 'nd-locked-tools')
  const button = (text: string, iconName: string, onClick: (pos: number) => void, labelOnly = true) => {
    const b = el('button', 'nd-locked-button')
    b.type = 'button'
    b.title = text
    b.setAttribute('aria-label', `${text}: ${lockedLabel(node)}`)
    b.append(icon(iconName), labelOnly ? '' : text)
    b.onmousedown = (e) => e.preventDefault()
    b.onclick = () => {
      const pos = getPos()
      if (pos !== undefined && view.editable) onClick(pos)
    }
    return b
  }
  if (node.attrs.classic) tools.append(button('Convert to blocks', 'magic', actions.convert, false))
  tools.append(
    button('Move up', 'arrow-up', (pos) => actions.move(pos, -1)),
    button('Move down', 'arrow-down', (pos) => actions.move(pos, 1)),
    button('Remove', 'trash-o', actions.remove),
  )
  head.append(label, tools)
  const note = el(
    'p',
    'nd-locked-note',
    node.attrs.classic
      ? 'Shown as WordPress shows it. It stays exactly as it is unless you convert it.'
      : 'Kept exactly as it is. You can move or remove it here, and edit it in WordPress.',
  )
  const preview = el('div', 'nd-locked-preview nd-story-preview')
  const source = (node.attrs.origin as Origin).source
  preview.innerHTML = renderStory(source.slice(0, PREVIEW_LIMIT), host().imageUrl)
  if (!preview.textContent!.trim() && !preview.querySelector('img')) preview.textContent = source.slice(0, 300)
  dom.append(head, note, preview)
  return {
    dom,
    update: (n) => n === node,
    selectNode: () => dom.classList.add('is-selected'),
    deselectNode: () => dom.classList.remove('is-selected'),
    stopEvent: (e) => e.target instanceof HTMLButtonElement,
    ignoreMutation: () => true,
  }
}
