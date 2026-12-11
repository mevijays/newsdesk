import { useEffect, useRef, type KeyboardEvent } from 'react'
import type { Issue, StoryLanguage } from '../api/types'
import { cx } from '../lib/cx'
import { Badge, Button, Icon, IconButton, IssueCard, Select, Field } from '../ui'
import { KINDS, openOf, type Item } from './review'

export const LANGUAGES: [StoryLanguage, string][] = [
  ['auto', 'Auto'],
  ['en', 'English'],
  ['hi', 'Hindi'],
  ['hinglish', 'Hinglish'],
]

export interface ReviewView {
  busy: boolean
  issue: Issue | null
  items: Item[] | null
  dropped: number
  model: string
  language: StoryLanguage
  /** The language the check ran with, to offer checking again after a change. */
  checkedLanguage: StoryLanguage | null
}

interface Props {
  view: ReviewView
  /** Sits in the page's side column on wide screens instead of over the page. */
  docked: boolean
  onLanguage: (l: StoryLanguage) => void
  onCheck: () => void
  onCancel: () => void
  onAccept: (id: string) => void
  onReject: (id: string) => void
  onAcceptKind: (kind: string) => void
  onShow: (id: string | null) => void
  onClose: () => void
  /** The suggestion to move focus to, after one was decided. */
  focusId: string | null
}

/** Text to show for a change; spaces alone would show as nothing. */
export function shown(text: string): string {
  if (text === '') return '(nothing)'
  if (text.trim() !== '') return text
  const n = [...text].length
  return n === 1 ? '(one space)' : `(${n} spaces)`
}

const stateText: Record<Item['state'], string> = { open: '', accepted: 'Accepted', rejected: 'Rejected', outdated: 'Outdated: the text changed' }

/** A panel beside the story, so the highlighted text stays in view. It is not modal. */
export function ReviewPanel({ view, docked, onLanguage, onCheck, onCancel, onAccept, onReject, onAcceptKind, onShow, onClose, focusId }: Props) {
  const panel = useRef<HTMLElement>(null)

  useEffect(() => panel.current?.querySelector<HTMLElement>('[data-first]')?.focus(), [])
  useEffect(() => {
    if (!focusId) return
    panel.current?.querySelector<HTMLElement>(`[data-id="${CSS.escape(focusId)}"]`)?.focus()
  }, [focusId])

  const moveFocus = (from: HTMLElement, step: 1 | -1) => {
    const cards = [...(panel.current?.querySelectorAll<HTMLElement>('[data-id]') ?? [])]
    cards[Math.max(0, Math.min(cards.length - 1, cards.indexOf(from) + step))]?.focus()
  }

  const keys = (e: KeyboardEvent<HTMLElement>, item: Item) => {
    if (e.target !== e.currentTarget) return
    const k = e.key.toLowerCase()
    if (k === 'arrowdown' || k === 'arrowup') {
      e.preventDefault()
      moveFocus(e.currentTarget, k === 'arrowdown' ? 1 : -1)
    } else if (item.state === 'open' && (k === 'a' || k === 'enter')) {
      e.preventDefault()
      onAccept(item.id)
    } else if (item.state === 'open' && (k === 'r' || k === 'delete' || k === 'backspace')) {
      e.preventDefault()
      onReject(item.id)
    }
  }

  const items = view.items ?? []
  const open = openOf(items)
  const where = (i: Item) => (i.key === 'title' ? 'Headline' : 'Story text')

  return (
    <aside
      ref={panel}
      aria-label="AI suggestions"
      onKeyDown={(e) => e.key === 'Escape' && onClose()}
      className={cx(
        'fixed inset-y-0 end-0 z-40 flex w-[22rem] max-w-[92vw] flex-col border-s border-line bg-surface shadow-float',
        docked && 'lg:sticky lg:top-20 lg:z-auto lg:max-h-[calc(100vh-6rem)] lg:w-auto lg:max-w-none lg:self-start lg:rounded-lg lg:border lg:shadow-none',
      )}
    >
      <div className="flex items-center justify-between border-b border-line px-4 py-2">
        <h2 className="font-semibold">
          <Icon name="magic" /> Spelling and grammar
        </h2>
        <IconButton icon="times" label="Close suggestions" onClick={onClose} />
      </div>
      <div className="space-y-3 border-b border-line px-4 py-3">
        <Field label="Story language" hint="Hinglish words are never treated as English mistakes.">
          <Select data-first value={view.language} onChange={(e) => onLanguage(e.target.value as StoryLanguage)} disabled={view.busy}>
            {LANGUAGES.map(([v, label]) => (
              <option key={v} value={v}>
                {label}
              </option>
            ))}
          </Select>
        </Field>
        {view.busy ? (
          <div className="flex items-center justify-between gap-3">
            <p aria-live="polite" className="text-sm text-soft">
              Checking… A model on this computer can take a minute or two.
            </p>
            <Button size="sm" onClick={onCancel}>
              Stop
            </Button>
          </div>
        ) : (
          view.checkedLanguage !== null &&
          view.checkedLanguage !== view.language && (
            <Button size="sm" icon="refresh" onClick={onCheck}>
              Check again in {LANGUAGES.find(([v]) => v === view.language)![1]}
            </Button>
          )
        )}
      </div>

      <div className="min-h-0 flex-1 overflow-y-auto px-4 py-3" aria-live="polite">
        {view.issue && (
          <IssueCard issue={view.issue}>
            <Button size="sm" className="mt-3" onClick={onCheck}>
              Try again
            </Button>
          </IssueCard>
        )}
        {view.items && !view.busy && (
          <>
            <p className="mb-3 text-sm text-soft">
              {items.length === 0
                ? 'No suggestions. The AI found nothing to change.'
                : `${open.length} of ${items.length} ${items.length === 1 ? 'suggestion' : 'suggestions'} left.`}
              {view.dropped > 0 &&
                ` ${view.dropped} more ${view.dropped === 1 ? 'was' : 'were'} left out because ${view.dropped === 1 ? 'it' : 'they'} would change numbers, quotations, the script or the language, or could not be placed.`}
            </p>
            {items.length > 0 && <p className="mb-3 text-xs text-faint">Keys on a suggestion: A or Enter accepts, R rejects, arrows move.</p>}
            {KINDS.filter((k) => items.some((i) => i.kind === k.kind)).map((k) => {
              const left = openOf(items, k.kind)
              return (
                <section key={k.kind} className="mb-5">
                  <div className="mb-2 flex items-center justify-between gap-2">
                    <h3 className="font-semibold">
                      {k.label} <span className="font-normal text-faint">({left.length})</span>
                    </h3>
                    {left.length > 1 && (
                      <Button size="sm" variant="ghost" onClick={() => onAcceptKind(k.kind)}>
                        Accept all {left.length}
                      </Button>
                    )}
                  </div>
                  <ol className="space-y-2">
                    {items
                      .filter((i) => i.kind === k.kind)
                      .map((i) => (
                        <li
                          key={i.id}
                          data-id={i.id}
                          tabIndex={0}
                          aria-label={`${k.label}: replace ${shown(i.find)} with ${shown(i.replace)}. ${i.reason} ${stateText[i.state]}`}
                          onKeyDown={(e) => keys(e, i)}
                          onFocus={() => i.state === 'open' && onShow(i.id)}
                          onMouseEnter={() => i.state === 'open' && onShow(i.id)}
                          className={cx(
                            'rounded-md border border-line p-3 focus-visible:outline-2 focus-visible:outline-accent',
                            i.state !== 'open' && 'opacity-60',
                          )}
                        >
                          <p className="text-xs text-faint">{where(i)}</p>
                          <p dir="auto" className="mt-1 wrap-anywhere">
                            <del className="text-danger decoration-2">{shown(i.find)}</del> <Icon name="long-arrow-right" className="text-faint" />{' '}
                            <ins className="font-semibold text-ok no-underline">{shown(i.replace)}</ins>
                          </p>
                          <p className="mt-1 text-sm text-soft">{i.reason}</p>
                          {i.state === 'open' ? (
                            <div className="mt-2 flex gap-2">
                              <Button size="sm" variant="primary" icon="check" onClick={() => onAccept(i.id)}>
                                Accept
                              </Button>
                              <Button size="sm" icon="times" onClick={() => onReject(i.id)}>
                                Reject
                              </Button>
                            </div>
                          ) : (
                            <p className="mt-2">
                              <Badge tone={i.state === 'accepted' ? 'ok' : i.state === 'outdated' ? 'warn' : 'neutral'}>{stateText[i.state]}</Badge>
                            </p>
                          )}
                        </li>
                      ))}
                  </ol>
                </section>
              )
            })}
            {view.model && <p className="text-xs text-faint">Suggestions by {view.model}. Check them: AI can be wrong.</p>}
          </>
        )}
      </div>
    </aside>
  )
}
