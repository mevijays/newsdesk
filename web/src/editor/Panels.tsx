// Panels that float next to the text: the selection toolbar, the link form, the "/" menu and the image settings.

import type { Editor } from '@tiptap/core'
import { posToDOMRect } from '@tiptap/core'
import { useEffect, useId, useState, type FormEvent, type RefObject } from 'react'
import { cx } from '../lib/cx'
import { Button, Dialog, Field, Icon, Input } from '../ui'
import { clearFormatting, insertBlock, linkAt, normalHref, removeLink, setLink, setWp, toggleMark } from './commands'
import type { EditorHost } from './contract'
import { editJson, jsonOf, wpOf } from './convert'
import { withClasses } from './html'
import { Floating } from './Floating'
import { BLOCK_ITEMS, INSERT_ITEMS, type Actions, type Item } from './items'
import { embedNode, galleryNode, imageAlign, imageWidth, needsPlugin, providerOf, replaceImage, setAlt, setImageAlign, setImageWidth, type ImageAlign } from './media'
import type { UiState } from './state'
import { Tool } from './Toolbar'

const selectionRect = (editor: Editor) => () => posToDOMRect(editor.view, editor.state.selection.from, editor.state.selection.to)
const nodeRect = (editor: Editor, pos: number) => () => (editor.view.nodeDOM(pos) as HTMLElement | null)?.getBoundingClientRect() ?? null

export function BubbleBar({ editor, ui, openLink }: { editor: Editor; ui: UiState; openLink: () => void }) {
  return (
    <Floating anchor={selectionRect(editor)} context={editor.view.dom} role="toolbar" label="Selected text" className="flex gap-0.5 p-1">
      <Tool icon="bold" label="Bold" keys="Mod-b" pressed={ui.marks.bold} onClick={() => toggleMark(editor, 'bold')} />
      <Tool icon="italic" label="Italic" keys="Mod-i" pressed={ui.marks.italic} onClick={() => toggleMark(editor, 'italic')} />
      <Tool icon="link" label="Link" keys="Mod-k" pressed={!!ui.href} onClick={openLink} />
      <Tool icon="strikethrough" label="Strikethrough" keys="Mod-Shift-x" pressed={ui.marks.strike} onClick={() => toggleMark(editor, 'strike')} />
      <Tool icon="eraser" label="Clear formatting" onClick={() => clearFormatting(editor)} />
    </Floating>
  )
}

export function LinkForm({ editor, onClose, notify }: { editor: Editor; onClose: () => void; notify: EditorHost['notify'] }) {
  const old = linkAt(editor.state)?.attrs.html as Record<string, string> | undefined
  const [href, setHref] = useState(old?.href ?? '')
  const [newTab, setNewTab] = useState(old?.target === '_blank')
  const [error, setError] = useState('')
  const id = useId()

  const close = () => {
    onClose()
    editor.view.focus()
  }
  const submit = (e: FormEvent) => {
    e.preventDefault()
    const normal = normalHref(href)
    if (!normal) return setError('Use a web address, an e-mail address or a phone number.')
    setLink(editor, normal, newTab)
    onClose()
    if (normal !== href.trim()) notify(`Linked to ${normal}`, 'info')
  }
  return (
    <Floating anchor={selectionRect(editor)} context={editor.view.dom} placement="bottom" label="Link" className="w-[min(24rem,calc(100vw-1rem))] p-3">
      <form onSubmit={submit} onKeyDown={(e) => e.key === 'Escape' && (e.preventDefault(), close())}>
        <label htmlFor={id} className="mb-1 block text-sm font-semibold">
          Link address
        </label>
        <div className="flex gap-2">
          <input
            id={id}
            autoFocus
            dir="ltr"
            value={href}
            onChange={(e) => (setHref(e.target.value), setError(''))}
            placeholder="https://"
            aria-invalid={!!error || undefined}
            aria-describedby={error ? `${id}-error` : undefined}
            className="min-h-9 min-w-0 flex-1 rounded-md border border-edge bg-surface px-2 text-ink"
          />
          <Button type="submit" variant="primary" size="sm">
            {old ? 'Update' : 'Add'}
          </Button>
        </div>
        {error && (
          <p id={`${id}-error`} role="alert" className="mt-1 text-sm text-danger">
            {error}
          </p>
        )}
        <div className="mt-2 flex flex-wrap items-center justify-between gap-2 text-sm">
          <label className="inline-flex items-center gap-2">
            <input type="checkbox" checked={newTab} onChange={(e) => setNewTab(e.target.checked)} className="size-4 accent-accent" />
            Open in a new tab
          </label>
          {old?.href && (
            <span className="flex gap-1">
              {normalHref(old.href) && (
                <a href={normalHref(old.href)!} target="_blank" rel="noopener noreferrer" className="rounded-md px-2 py-1 text-accent underline">
                  Open
                </a>
              )}
              <button type="button" className="rounded-md px-2 py-1 text-danger hover:bg-danger-wash" onClick={() => (removeLink(editor), onClose())}>
                Remove link
              </button>
            </span>
          )}
        </div>
      </form>
    </Floating>
  )
}

/** The "/" menu. The keys reach it through the editor, so the cursor stays in the text. */
export function SlashMenu({
  editor,
  query,
  actions,
  keys,
}: {
  editor: Editor
  query: string
  actions: Actions
  keys: RefObject<((e: KeyboardEvent) => boolean) | null>
}) {
  const items = [...BLOCK_ITEMS.slice(1), ...INSERT_ITEMS].filter(
    (i) => (!i.images || actions.canUseImages) && (!query || `${i.label} ${i.keywords}`.toLowerCase().includes(query)),
  )
  const [active, setActive] = useState(0)
  const [closedFor, setClosedFor] = useState<string | null>(null)
  const id = useId()
  const at = Math.min(active, items.length - 1)
  useEffect(() => setActive(0), [query])

  const choose = (item: Item) => {
    const { $from } = editor.state.selection
    editor.view.dispatch(editor.state.tr.delete($from.start(), $from.end()))
    item.run(actions)
  }
  const onKey = (e: KeyboardEvent) => {
    if (closedFor === query || !items.length) return false
    if (e.key === 'ArrowDown' || e.key === 'ArrowUp') setActive((at + (e.key === 'ArrowDown' ? 1 : items.length - 1)) % items.length)
    else if (e.key === 'Enter' || e.key === 'Tab') choose(items[at]!)
    else if (e.key === 'Escape') setClosedFor(query)
    else return false
    return true
  }
  useEffect(() => {
    keys.current = onKey
    return () => void (keys.current = null)
  })
  if (closedFor === query || !items.length) return null
  return (
    <Floating anchor={selectionRect(editor)} context={editor.view.dom} placement="bottom-start" className="max-h-72 w-64 overflow-y-auto p-1">
      <div role="listbox" id={id} aria-label="Insert a block">
        {items.map((item, i) => (
          <div
            key={item.label}
            role="option"
            aria-selected={i === at}
            onMouseEnter={() => setActive(i)}
            onClick={() => choose(item)}
            className={cx('flex cursor-pointer items-center gap-2.5 rounded-sm px-2.5 py-1.5', i === at && 'bg-accent-wash text-accent')}
          >
            <Icon name={item.icon} className="text-soft" />
            {item.label}
          </div>
        ))}
      </div>
      <p className="px-2.5 pt-1 pb-0.5 text-xs text-faint">↑↓ to choose, Enter to insert, Esc to close</p>
    </Floating>
  )
}

export function EmbedOffer({ editor, pos, url, onClose }: { editor: Editor; pos: number; url: string; onClose: () => void }) {
  const accept = () => {
    const node = embedNode(editor.schema, url)
    const current = editor.state.doc.nodeAt(pos)
    if (!node || !current) return onClose()
    editor.view.dispatch(editor.state.tr.replaceWith(pos, pos + current.nodeSize, node))
    onClose()
    editor.view.focus()
  }
  return (
    <Floating anchor={nodeRect(editor, pos)} context={editor.view.dom} placement="bottom-start" className="flex items-center gap-2 p-1.5 ps-3 text-sm">
      <span>Show as a {providerOf(url)?.name} embed?</span>
      <Button size="sm" variant="primary" onClick={accept}>
        Embed
      </Button>
      <Button size="sm" variant="ghost" onClick={onClose}>
        Keep link
      </Button>
    </Floating>
  )
}

export function EmbedDialog({ editor, onClose }: { editor: Editor; onClose: () => void }) {
  const [url, setUrl] = useState('')
  const [error, setError] = useState('')
  const submit = (e: FormEvent) => {
    e.preventDefault()
    const node = URL.canParse(url.trim()) ? embedNode(editor.schema, url.trim()) : null
    if (!node) return setError('Use the address of a YouTube video or of a post on X, Instagram or Facebook.')
    onClose()
    insertBlock(editor, node)
  }
  return (
    <Dialog title="Embed a video or post" onClose={onClose}>
      <form onSubmit={submit}>
        <Field label="Address" error={error} hint={needsPlugin(url.trim()) ? 'The site shows Instagram and Facebook posts as a link unless it has a plugin for them.' : 'YouTube, X, Instagram or Facebook'}>
          <Input data-autofocus dir="ltr" value={url} onChange={(e) => (setUrl(e.target.value), setError(''))} placeholder="https://www.youtube.com/watch?v=…" />
        </Field>
        <div className="mt-6 flex justify-end gap-3">
          <Button onClick={onClose}>Cancel</Button>
          <Button type="submit" variant="primary">
            Embed
          </Button>
        </div>
      </form>
    </Dialog>
  )
}

const ALIGNS: [ImageAlign, string, string][] = [
  ['none', 'No alignment', 'square-o'],
  ['left', 'Left, text wraps', 'align-left'],
  ['center', 'Centre', 'align-center'],
  ['right', 'Right, text wraps', 'align-right'],
  ['wide', 'Wide', 'arrows-h'],
  ['full', 'Full width', 'expand'],
]
const WIDTHS: [string, number | null][] = [
  ['Original size', null],
  ['Large, 800 px', 800],
  ['Medium, 500 px', 500],
  ['Small, 300 px', 300],
]

export function ImagePanel({ editor, pos, inGallery, host }: { editor: Editor; pos: number; inGallery: boolean; host: EditorHost }) {
  const node = editor.state.doc.nodeAt(pos)
  const altId = useId()
  if (!node || node.type.name !== 'image') return null
  const alt = wpOf(node)?.parts?.img?.alt ?? ''
  const replace = async () => {
    const [media] = await host.pickImages({ multiple: false })
    if (media) setWp(editor, pos, (_, n) => replaceImage(n, media))
  }
  const remove = () => {
    editor.chain().focus().deleteRange({ from: pos, to: pos + node.nodeSize }).run()
  }
  return (
    <Floating anchor={nodeRect(editor, pos)} context={editor.view.dom} placement="top" label="Image settings" className="w-[min(30rem,calc(100vw-1rem))] p-2.5">
      <div className="flex flex-wrap items-end gap-2">
        <div className="min-w-48 flex-1">
          <label htmlFor={altId} className="mb-1 block text-sm font-semibold">
            Alt text {!alt && <span className="font-normal text-warn">(missing)</span>}
          </label>
          <input
            id={altId}
            dir="auto"
            value={alt}
            onChange={(e) => setWp(editor, pos, (wp) => setAlt(wp, e.target.value))}
            onKeyDown={(e) => e.key === 'Escape' && editor.view.focus()}
            placeholder="What the picture shows"
            className="min-h-9 w-full rounded-md border border-edge bg-surface px-2 text-ink"
          />
        </div>
        {!inGallery && (
          <select
            aria-label="Size"
            value={String(imageWidth(node) ?? '')}
            onChange={(e) => setWp(editor, pos, (wp) => setImageWidth(wp, Number(e.target.value) || null))}
            className="min-h-9 rounded-md border border-edge bg-surface px-2 text-ink"
          >
            {WIDTHS.map(([label, w]) => (
              <option key={label} value={w ?? ''}>
                {label}
              </option>
            ))}
          </select>
        )}
      </div>
      <div className="mt-2 flex flex-wrap items-center gap-0.5" role="group" aria-label="Image tools">
        {!inGallery &&
          ALIGNS.map(([a, label, icon]) => (
            <Tool key={a} icon={icon} label={label} pressed={imageAlign(node) === a} onClick={() => setWp(editor, pos, (wp) => setImageAlign(wp, a))} />
          ))}
        <span className="grow" />
        {host.canUseImages && (
          <Button size="sm" variant="ghost" icon="refresh" onClick={() => void replace()}>
            Replace
          </Button>
        )}
        <Button size="sm" variant="ghost" icon="trash-o" onClick={remove} className="text-danger">
          Remove
        </Button>
      </div>
    </Floating>
  )
}

export function GalleryBar({ editor, pos, host }: { editor: Editor; pos: number; host: EditorHost }) {
  const node = editor.state.doc.nodeAt(pos)
  if (!node || node.type.name !== 'gallery') return null
  const columns = Number(jsonOf(node).columns) || 0
  const add = async () => {
    const items = await host.pickImages({ multiple: true })
    if (!items.length) return
    const end = pos + node.nodeSize - 1 - node.lastChild!.nodeSize
    editor.view.dispatch(editor.state.tr.insert(end, galleryNode(editor.schema, items).children.slice(0, -1)))
  }
  const setColumns = (n: number) =>
    setWp(editor, pos, (wp) => ({
      ...wp,
      json: editJson(wp.json, { columns: n || undefined }),
      root: withClasses(wp.root, [n ? `columns-${n}` : 'columns-default'], (c) => c.startsWith('columns-')),
    }))
  return (
    <Floating anchor={nodeRect(editor, pos)} context={editor.view.dom} placement="bottom" label="Gallery settings" className="flex items-center gap-2 p-1.5 text-sm">
      {host.canUseImages && (
        <Button size="sm" variant="ghost" icon="plus" onClick={() => void add()}>
          Add pictures
        </Button>
      )}
      <select aria-label="Columns" value={columns} onChange={(e) => setColumns(Number(e.target.value))} className="min-h-8 rounded-md border border-edge bg-surface px-2">
        {[0, 2, 3, 4].map((n) => (
          <option key={n} value={n}>
            {n ? `${n} columns` : 'Automatic columns'}
          </option>
        ))}
      </select>
    </Floating>
  )
}
