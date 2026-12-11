import { useId } from 'react'
import type { AIRewrite, Issue, RewriteMode } from '../api/types'
import { SideBySide } from '../stories/compare/SideBySide'
import { Button, Icon, IconButton, IssueCard, Modal } from '../ui'

export const MODES: { mode: RewriteMode; label: string; title: string }[] = [
  { mode: 'shorter', label: 'Make shorter', title: 'Shorter version' },
  { mode: 'longer', label: 'Make longer', title: 'Longer version' },
  { mode: 'simpler', label: 'Make simpler', title: 'Simpler version' },
  { mode: 'formal', label: 'Make more formal', title: 'More formal version' },
  { mode: 'headlines', label: 'Suggest headlines', title: 'Headline ideas' },
  { mode: 'summary', label: 'Write a summary', title: 'Summary' },
]

export interface RewriteView {
  mode: RewriteMode
  /** What was sent: the selection or the whole story. */
  scope: 'selection' | 'story'
  original: string
  /** The text as it streams in. */
  streamed: string
  result: AIRewrite | null
  issue: Issue | null
  busy: boolean
  /** Headline options already put into the headline. */
  used: string[]
  /** The text changed while the AI was writing, so Accept cannot place it. */
  moved: boolean
  /** The headline before an option was picked, for Undo; null when there is nothing to undo. */
  previous: string | null
}

interface Props {
  view: RewriteView
  headline: string
  onAccept: () => void
  onExcerpt: () => void
  onHeadline: (text: string) => void
  onUndoHeadline: () => void
  onRetry: () => void
  onClose: () => void
}

export function RewriteDialog({ view, headline, onAccept, onExcerpt, onHeadline, onUndoHeadline, onRetry, onClose }: Props) {
  const titleId = useId()
  const meta = MODES.find((m) => m.mode === view.mode)!
  const from = view.scope === 'selection' ? 'the selected text' : 'the whole story'
  const done = !!view.result && !view.busy
  const headlines = view.mode === 'headlines'
  const replaceLabel = view.scope === 'selection' ? 'Replace the selection' : 'Replace the story text'

  return (
    <Modal onClose={onClose} labelledBy={titleId} className="m-auto w-[min(60rem,calc(100vw-2rem))] max-h-[calc(100dvh-2rem)] overflow-y-auto rounded-lg">
      <div className="p-6">
        <div className="mb-1 flex items-start justify-between gap-4">
          <h2 id={titleId} className="font-serif text-xl/7 font-bold">
            <Icon name="magic" /> {meta.title}
          </h2>
          <IconButton icon="times" label="Close" onClick={onClose} className="-me-2 -mt-1.5" />
        </div>
        <p className="mb-4 text-sm text-soft">
          Written by AI from {from}
          {view.result?.model ? ` with ${view.result.model}` : ''}. Nothing changes in the story until you accept it.
        </p>

        <div aria-live="polite" aria-busy={view.busy}>
          {view.issue && <IssueCard issue={view.issue} />}

          {view.busy && (
            <div className="grid gap-4 md:grid-cols-2">
              <section className="min-w-0 rounded-lg border border-line bg-surface p-4">
                <h3 className="mb-2 text-sm font-semibold text-soft">Original</h3>
                <div dir="auto" className="font-serif text-base/7 whitespace-pre-wrap wrap-anywhere">
                  {view.original}
                </div>
              </section>
              <section className="min-w-0 rounded-lg border border-line bg-surface p-4">
                <h3 className="mb-2 text-sm font-semibold text-soft">Being written…</h3>
                <div dir="auto" className="font-serif text-base/7 whitespace-pre-wrap wrap-anywhere">
                  {view.streamed || <span className="text-faint">Waiting for the first words. A model on this computer can take a while.</span>}
                  <span aria-hidden="true" className="ms-0.5 inline-block h-4 w-1.5 animate-pulse bg-accent align-middle" />
                </div>
              </section>
            </div>
          )}

          {done && view.result!.warnings && view.result!.warnings.length > 0 && (
            <div className="mb-4 space-y-2">
              {view.result!.warnings.map((w) => (
                <IssueCard key={w.code + w.detail} issue={w} />
              ))}
            </div>
          )}

          {done && !headlines && <SideBySide left={{ label: 'Original', text: view.original }} right={{ label: meta.title, text: view.result!.text }} />}

          {done && headlines && (
            <>
              <div className="mb-2 flex flex-wrap items-center justify-between gap-2">
                <p className="text-sm text-soft">
                  Current headline:{' '}
                  <span dir="auto" className="text-ink">
                    {headline || 'none'}
                  </span>
                </p>
                {view.previous !== null && (
                  <Button size="sm" variant="ghost" icon="undo" onClick={onUndoHeadline}>
                    Undo: back to the earlier headline
                  </Button>
                )}
              </div>
              <ul className="space-y-2">
                {(view.result!.options ?? []).map((o) => {
                  const used = view.used.includes(o)
                  return (
                    <li key={o} className="flex items-center justify-between gap-3 rounded-md border border-line p-3">
                      <span dir="auto" className="font-serif text-lg/7">
                        {o}
                      </span>
                      <Button size="sm" variant={used ? 'ghost' : 'secondary'} disabled={o === headline} onClick={() => onHeadline(o)}>
                        {o === headline ? 'In use' : 'Use as headline'}
                      </Button>
                    </li>
                  )
                })}
              </ul>
            </>
          )}

          {view.moved && (
            <p role="alert" className="mt-4 rounded-md bg-warn-wash p-3">
              The text in the story changed while the AI was writing, so this version cannot be put in its place. Try again.
            </p>
          )}
        </div>

        <div className="mt-6 flex flex-wrap justify-end gap-3">
          <Button onClick={onClose}>{done && headlines ? 'Close' : 'Cancel'}</Button>
          {(done || view.issue) && (
            <Button icon="refresh" onClick={onRetry}>
              Try again
            </Button>
          )}
          {done && view.mode === 'summary' && (
            <Button variant={view.scope === 'story' ? 'primary' : 'secondary'} onClick={onExcerpt}>
              Use as excerpt
            </Button>
          )}
          {done && !headlines && !(view.mode === 'summary' && view.scope === 'story') && (
            <Button variant="primary" icon="check" onClick={onAccept} disabled={view.moved}>
              {replaceLabel}
            </Button>
          )}
        </div>
      </div>
    </Modal>
  )
}
