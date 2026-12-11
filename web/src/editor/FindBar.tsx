import type { Editor } from '@tiptap/core'
import { useEditorState } from '@tiptap/react'
import { useEffect, useId, useRef, useState } from 'react'
import { Button } from '../ui'
import { findKey, goToMatch, replaceAll, replaceCurrent, setFind } from './find'
import { Tool } from './Toolbar'

export function FindBar({ editor, onClose }: { editor: Editor; onClose: () => void }) {
  const found = useEditorState({ editor, selector: ({ editor: e }) => findKey.getState(e.state)! })
  const [replacement, setReplacement] = useState('')
  const input = useRef<HTMLInputElement>(null)
  const id = useId()
  const { view } = editor

  useEffect(() => {
    // Start with the selected text, as other editors do.
    const { from, to, empty } = view.state.selection
    const selected = empty ? '' : view.state.doc.textBetween(from, to, ' ').slice(0, 200)
    if (selected && !selected.includes('\n')) setFind(view, { query: selected })
    input.current?.select()
    return () => setFind(view, { query: '' })
  }, [view])

  const close = () => {
    onClose()
    view.focus()
  }
  const count = found.matches.length
  const status = !found.query ? '' : count ? `${found.current + 1} of ${count}` : 'No matches'

  return (
    <div
      role="search"
      aria-label="Find and replace"
      className="nd-findbar flex flex-wrap items-center gap-2 border-b border-line bg-sunken px-3 py-2 text-sm"
      onKeyDown={(e) => e.key === 'Escape' && (e.preventDefault(), close())}
    >
      <input
        ref={input}
        aria-label="Find"
        placeholder="Find"
        dir="auto"
        value={found.query}
        onChange={(e) => setFind(view, { query: e.target.value })}
        onKeyDown={(e) => e.key === 'Enter' && (e.preventDefault(), goToMatch(view, e.shiftKey ? -1 : 1))}
        className="min-h-9 w-44 grow rounded-md border border-edge bg-surface px-2 text-ink sm:grow-0"
      />
      <span id={id} aria-live="polite" className="min-w-20 text-soft">
        {status}
        {found.locked > 0 && <span className="block text-xs text-warn">{found.locked} more in locked blocks</span>}
      </span>
      <Tool icon="chevron-up" label="Previous match" disabled={!count} onClick={() => goToMatch(view, -1)} />
      <Tool icon="chevron-down" label="Next match" disabled={!count} onClick={() => goToMatch(view, 1)} />
      <label className="inline-flex items-center gap-1.5">
        <input type="checkbox" checked={found.caseSensitive} onChange={(e) => setFind(view, { caseSensitive: e.target.checked })} className="size-4 accent-accent" />
        Match case
      </label>
      <input
        aria-label="Replace with"
        placeholder="Replace with"
        dir="auto"
        value={replacement}
        onChange={(e) => setReplacement(e.target.value)}
        className="min-h-9 w-44 grow rounded-md border border-edge bg-surface px-2 text-ink sm:grow-0"
      />
      <Button size="sm" disabled={!count} onClick={() => replaceCurrent(view, replacement)}>
        Replace
      </Button>
      <Button size="sm" disabled={!count} onClick={() => replaceAll(view, replacement)}>
        Replace all
      </Button>
      <Tool icon="times" label="Close find" onClick={close} />
    </div>
  )
}
