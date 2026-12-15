import { useEffect } from 'react'
import { Dialog } from '../ui'

const isMac = typeof navigator !== 'undefined' && /Mac|iPhone|iPad/.test(navigator.platform)
/** As the editor's toolbar writes them; not imported from there, which would load the editor. */
const shortcut = (keys: string) =>
  keys
    .replace('Mod', isMac ? '⌘' : 'Ctrl')
    .replace('Alt', isMac ? '⌥' : 'Alt')
    .replace('Shift', isMac ? '⇧' : 'Shift')
    .replace(/-/g, isMac ? '' : '+')

/** Every shortcut, in the words of docs/USER_GUIDE.md. Mod is Ctrl, or ⌘ on a Mac. */
export const shortcutGroups: { title: string; keys: [string, string][] }[] = [
  {
    title: 'Anywhere',
    keys: [
      ['?', 'Show these shortcuts'],
      ['Alt-N', 'New story'],
      ['Tab', 'Move to the next button or field; Shift+Tab goes back'],
      ['Escape', 'Close a dialog or menu'],
    ],
  },
  {
    title: 'In a story',
    keys: [
      ['Mod-s', 'Save a version in the history'],
      ['Enter', 'In the headline: go to the story text'],
      ['Mod-f', 'Find and replace'],
      ['/', 'At the start of an empty line: add a block, such as an image or a table'],
    ],
  },
  {
    title: 'Formatting text',
    keys: [
      ['Mod-b', 'Bold'],
      ['Mod-i', 'Italic'],
      ['Mod-k', 'Add or change a link'],
      ['Mod-Shift-x', 'Strikethrough'],
      ['Mod-Alt-0', 'Normal paragraph'],
      ['Mod-Alt-2', 'Heading (also 3 and 4 for smaller headings)'],
      ['Mod-Shift-8', 'Bulleted list'],
      ['Mod-Shift-7', 'Numbered list'],
      ['Mod-Shift-9', 'Quote'],
      ['Alt-Shift-ArrowUp', 'Move the block up (ArrowDown: down)'],
      ['Shift-Enter', 'New line in the same paragraph'],
      ['Mod-z', 'Undo; Mod+Shift+Z redoes'],
    ],
  },
]

const keyText = (keys: string) => (keys.length === 1 ? keys : shortcut(keys).replace('ArrowUp', '↑').replace('ArrowDown', '↓'))

/** Opens the list of keyboard shortcuts with "?", except while typing or in a dialog. */
export function useShortcutsKey(open: () => void) {
  useEffect(() => {
    const key = (e: KeyboardEvent) => {
      const typing = e.target instanceof HTMLElement && e.target.closest('input, textarea, select, [contenteditable="true"]')
      if (e.key === '?' && !e.ctrlKey && !e.metaKey && !e.altKey && !typing && !document.querySelector('dialog[open]')) {
        e.preventDefault()
        open()
      }
    }
    document.addEventListener('keydown', key)
    return () => document.removeEventListener('keydown', key)
  }, [open])
}

export function ShortcutsDialog({ onClose }: { onClose: () => void }) {
  return (
    <Dialog title="Keyboard shortcuts" onClose={onClose}>
      {/* Scrolls on small screens; focusable so the arrow keys can scroll it too. */}
      <div tabIndex={0} role="region" aria-label="Shortcuts" className="max-h-[60vh] space-y-5 overflow-y-auto pe-1">
        {shortcutGroups.map((g) => (
          <section key={g.title}>
            <h3 className="mb-1.5 font-semibold">{g.title}</h3>
            <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-1.5">
              {g.keys.map(([keys, text]) => (
                <div key={keys} className="contents">
                  <dt>
                    <kbd className="rounded-sm border border-edge bg-sunken px-1.5 py-0.5 font-mono text-sm whitespace-nowrap">{keyText(keys)}</kbd>
                  </dt>
                  <dd className="text-soft">{text}</dd>
                </div>
              ))}
            </dl>
          </section>
        ))}
        <p className="text-sm text-soft">Press ? again on any screen to see this list.</p>
      </div>
    </Dialog>
  )
}
