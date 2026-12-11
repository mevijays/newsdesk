import type { Editor } from '@tiptap/core'
import { useRef, type FocusEvent, type KeyboardEvent } from 'react'
import { cx } from '../lib/cx'
import { Icon, Menu, type MenuItem } from '../ui'
import { clearFormatting, setKind, setTextAlign, toggleMark, type BlockKind, type TextAlign } from './commands'
import { BLOCK_ITEMS, INSERT_ITEMS, type Actions } from './items'
import type { UiState } from './state'

const isMac = typeof navigator !== 'undefined' && /Mac|iPhone|iPad/.test(navigator.platform)
export const shortcut = (keys: string) => keys.replace('Mod', isMac ? '⌘' : 'Ctrl').replace('Alt', isMac ? '⌥' : 'Alt').replace('Shift', isMac ? '⇧' : 'Shift').replace(/-/g, isMac ? '' : '+')

interface ToolProps {
  icon: string
  label: string
  keys?: string
  pressed?: boolean
  disabled?: boolean
  onClick: () => void
}

export function Tool({ icon, label, keys, pressed, disabled, onClick }: ToolProps) {
  const title = keys ? `${label} (${shortcut(keys)})` : label
  return (
    <button
      type="button"
      aria-label={label}
      aria-pressed={pressed}
      aria-keyshortcuts={keys?.replace('Mod', isMac ? 'Meta' : 'Control')}
      title={title}
      disabled={disabled}
      onMouseDown={(e) => e.preventDefault()}
      onClick={onClick}
      className={cx(
        'nd-tool inline-grid size-9 shrink-0 place-items-center rounded-md text-soft hover:bg-sunken hover:text-ink disabled:opacity-40',
        pressed && 'bg-accent-wash text-accent',
      )}
    >
      <Icon name={icon} />
    </button>
  )
}

const KIND_LABELS: Record<BlockKind, string> = {
  paragraph: 'Paragraph',
  heading2: 'Heading 2',
  heading3: 'Heading 3',
  heading4: 'Heading 4',
  bulletList: 'Bulleted list',
  orderedList: 'Numbered list',
  quote: 'Quote',
  pullquote: 'Pullquote',
  code: 'Code',
}

/** Arrow keys move between the controls of a toolbar; Tab leaves it. */
function useRoving() {
  const ref = useRef<HTMLDivElement>(null)
  const controls = () => [...(ref.current?.querySelectorAll<HTMLButtonElement>('button:not([role=menuitem]):not(:disabled)') ?? [])]
  const onKeyDown = (e: KeyboardEvent) => {
    if ((e.target as HTMLElement).getAttribute('role') === 'menuitem') return
    const all = controls()
    const at = all.indexOf(document.activeElement as HTMLButtonElement)
    const to = { ArrowRight: at + 1, ArrowLeft: at - 1, Home: 0, End: all.length - 1 }[e.key]
    if (to === undefined || at < 0) return
    e.preventDefault()
    all.at(to % all.length)?.focus()
  }
  const onFocus = (e: FocusEvent) => {
    for (const b of controls()) b.tabIndex = b === e.target ? 0 : -1
  }
  return { ref, onKeyDown, onFocus }
}

interface ToolbarProps {
  editor: Editor
  ui: UiState
  actions: Actions
  openLink: () => void
  openFind: () => void
}

export function Toolbar({ editor, ui, actions, openLink, openFind }: ToolbarProps) {
  const roving = useRoving()
  const menuItem = (item: (typeof BLOCK_ITEMS)[number]): MenuItem => ({ label: item.label, icon: item.icon, onSelect: () => item.run(actions) })
  const inserts = INSERT_ITEMS.filter((i) => !i.images || actions.canUseImages).map(menuItem)
  const align = (a: TextAlign, label: string, icon: string): MenuItem => ({
    label,
    icon: ui.align === a ? 'check' : icon,
    onSelect: () => setTextAlign(editor, a),
  })
  const formats: MenuItem[] = [
    { label: 'Strikethrough', icon: 'strikethrough', hint: shortcut('Mod-Shift-x'), onSelect: () => toggleMark(editor, 'strike') },
    { label: 'Inline code', icon: 'code', hint: shortcut('Mod-e'), onSelect: () => toggleMark(editor, 'code') },
    { label: 'Subscript', icon: 'subscript', hint: shortcut('Mod-,'), onSelect: () => toggleMark(editor, 'subscript') },
    { label: 'Superscript', icon: 'superscript', hint: shortcut('Mod-.'), onSelect: () => toggleMark(editor, 'superscript') },
    { ...align('', 'Default alignment', 'align-left'), divider: true },
    align('center', 'Align centre', 'align-center'),
    align('right', 'Align right', 'align-right'),
    { label: 'Clear formatting', icon: 'eraser', onSelect: () => clearFormatting(editor), divider: true },
  ]
  const kind = ui.kind ? KIND_LABELS[ui.kind] : 'Block'

  return (
    <div className="nd-toolbar sticky top-[var(--nd-toolbar-top,0px)] z-20 border-b border-line bg-surface/95 backdrop-blur-sm">
      <div
        ref={roving.ref}
        role="toolbar"
        aria-label="Formatting"
        onKeyDown={roving.onKeyDown}
        onFocus={roving.onFocus}
        className="flex flex-wrap items-center gap-0.5 px-2 py-1"
      >
        <Menu
          items={BLOCK_ITEMS.map(menuItem)}
          trigger={(props) => (
            <button
              {...props}
              aria-label={`Block type: ${kind}`}
              onMouseDown={(e) => e.preventDefault()}
              className="inline-flex h-9 min-w-32 items-center justify-between gap-2 rounded-md px-2.5 text-sm font-semibold hover:bg-sunken"
            >
              {kind}
              <Icon name="angle-down" className="text-soft" />
            </button>
          )}
        />
        <Divider />
        <Tool icon="bold" label="Bold" keys="Mod-b" pressed={ui.marks.bold} onClick={() => toggleMark(editor, 'bold')} />
        <Tool icon="italic" label="Italic" keys="Mod-i" pressed={ui.marks.italic} onClick={() => toggleMark(editor, 'italic')} />
        <Tool icon="link" label="Link" keys="Mod-k" pressed={!!ui.href} onClick={openLink} />
        <Divider />
        <Tool icon="list-ul" label="Bulleted list" keys="Mod-Shift-8" pressed={ui.kind === 'bulletList'} onClick={() => setKind(editor, 'bulletList')} />
        <Tool icon="list-ol" label="Numbered list" keys="Mod-Shift-7" pressed={ui.kind === 'orderedList'} onClick={() => setKind(editor, 'orderedList')} />
        <Tool icon="quote-left" label="Quote" keys="Mod-Shift-9" pressed={ui.kind === 'quote'} onClick={() => setKind(editor, 'quote')} />
        {actions.canUseImages && <Tool icon="picture-o" label="Image" onClick={actions.addImage} />}
        <MenuButton icon="plus" label="Insert" items={inserts} />
        <MenuButton icon="ellipsis-h" label="More formatting" items={formats} />
        <span className="grow" />
        <Tool icon="search" label="Find and replace" keys="Mod-f" onClick={openFind} />
        <Tool icon="undo" label="Undo" keys="Mod-z" disabled={!ui.canUndo} onClick={() => editor.chain().focus().undo().run()} />
        <Tool icon="repeat" label="Redo" keys="Mod-Shift-z" disabled={!ui.canRedo} onClick={() => editor.chain().focus().redo().run()} />
      </div>
      {ui.inTable && <TableTools editor={editor} />}
    </div>
  )
}

const Divider = () => <span aria-hidden="true" className="mx-1 h-5 w-px bg-line" />

function MenuButton({ icon, label, items }: { icon: string; label: string; items: MenuItem[] }) {
  return (
    <Menu
      items={items}
      trigger={(props) => (
        <button
          {...props}
          aria-label={label}
          title={label}
          onMouseDown={(e) => e.preventDefault()}
          className="inline-grid size-9 place-items-center rounded-md text-soft hover:bg-sunken hover:text-ink"
        >
          <Icon name={icon} />
        </button>
      )}
    />
  )
}

function TableTools({ editor }: { editor: Editor }) {
  const roving = useRoving()
  const run = (fn: (c: ReturnType<Editor['chain']>) => ReturnType<Editor['chain']>) => () => fn(editor.chain().focus()).run()
  const inHead = editor.state.selection.$from.node(-1)?.attrs.section === 'head'
  return (
    <div
      ref={roving.ref}
      role="toolbar"
      aria-label="Table"
      onKeyDown={roving.onKeyDown}
      onFocus={roving.onFocus}
      className="flex flex-wrap items-center gap-0.5 border-t border-line px-2 py-1 text-sm"
    >
      <span className="px-1.5 font-semibold text-soft">Table</span>
      <Tool icon="arrow-up" label="Add row above" disabled={inHead} onClick={run((c) => c.addRowBefore())} />
      <Tool icon="arrow-down" label="Add row below" onClick={run((c) => c.addRowAfter())} />
      <Tool icon="arrow-left" label="Add column before" onClick={run((c) => c.addColumnBefore())} />
      <Tool icon="arrow-right" label="Add column after" onClick={run((c) => c.addColumnAfter())} />
      <Tool icon="minus-square-o" label="Delete row" onClick={run((c) => c.deleteRow())} />
      <Tool icon="minus-square" label="Delete column" onClick={run((c) => c.deleteColumn())} />
      <Tool icon="header" label="Header row" pressed={inHead} onClick={() => toggleHeaderRow(editor)} />
      <Tool icon="trash-o" label="Delete table" onClick={() => deleteTable(editor)} />
    </div>
  )
}

/** Makes the first row the table's head, or a normal row again. */
function toggleHeaderRow(editor: Editor) {
  const { state } = editor
  const { $from } = state.selection
  let depth = $from.depth
  while (depth > 0 && $from.node(depth).type.name !== 'table') depth--
  const table = $from.node(depth)
  const first = table.firstChild!
  const head = first.attrs.section !== 'head'
  const { tableHeader, tableCell, tableRow } = state.schema.nodes
  const cells = first.children.map((c) => (head ? tableHeader! : tableCell!).create(c.attrs, c.content))
  const start = $from.start(depth)
  editor.view.dispatch(state.tr.replaceWith(start, start + first.nodeSize, tableRow!.create({ section: head ? 'head' : 'body' }, cells)))
  editor.view.focus()
}

function deleteTable(editor: Editor) {
  const { $from } = editor.state.selection
  for (let d = $from.depth; d > 0; d--) {
    if ($from.node(d).type.name !== 'tableBlock') continue
    editor.chain().focus().deleteRange({ from: $from.before(d), to: $from.after(d) }).run()
    return
  }
}
