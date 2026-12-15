import { createContext, use, useEffect, useId, useMemo, useState } from 'react'
import { MAX_LINK_CHECK } from '../../api/types'
import { cx } from '../../lib/cx'
import { Button, Icon, Spinner } from '../../ui'
import { linksToCheck, readStory, runChecklist, type CheckInput, type CheckItem, type FixTarget } from './rules'
import { checkedWhen, useLinkCheck, type LinkState } from './useLinkCheck'

/** Set by the story screen: closes what is open and takes the writer to the place to fix. */
export const FixContext = createContext<((target: FixTarget) => void) | null>(null)
export const useFix = () => use(FixContext)

/** Runs the checklist on the story as it is now, with its links checked when online. */
export function useChecklist(input: Omit<CheckInput, 'links'>, { delay = 0 }: { delay?: number } = {}) {
  const { story, profile } = input
  const { urls, skipped } = useMemo(() => linksToCheck(story.content, profile.siteUrl, MAX_LINK_CHECK), [story.content, profile.siteUrl])
  const { state, recheck } = useLinkCheck(urls, { delay })
  const results = state.kind === 'done' ? state.results : undefined
  const items = useMemo(
    () => runChecklist({ ...input, links: results }),
    // The input object is new on every render; these are what it holds.
    [story.title, story.content, story.excerpt, story.featuredMediaId, story.categories, story.meta, input.featured, input.categories, profile.hasCompanion, profile.siteUrl, results],
  )
  const unchecked = useMemo(
    () => (results ? readStory(story.content, profile.siteUrl).links.filter((l) => results.get(l.url)?.problem === 'unchecked') : []),
    [results, story.content, profile.siteUrl],
  )
  return { items, links: state, recheck, skipped, unchecked }
}

export type ChecklistResult = ReturnType<typeof useChecklist>

interface Props {
  list: ChecklistResult
  /** The heading, also the region's name. */
  title: string
  /** For the side panel: the title is only read out, and passed checks are left out. */
  compact?: boolean
  onFix?: (target: FixTarget) => void
  className?: string
}

/** The checklist: what to look at first, then suggestions, then what passed. Never a blocker. */
export function Checklist({ list, title, compact, onFix, className }: Props) {
  const id = useId()
  const { items } = list
  const problems = items.filter((i) => !i.ok && !i.suggestion)
  const suggestions = items.filter((i) => !i.ok && i.suggestion)
  const passed = items.filter((i) => i.ok)
  const summary = !problems.length
    ? suggestions.length
      ? 'Ready. There are suggestions below.'
      : 'Everything looks ready.'
    : `${problems.length} ${problems.length === 1 ? 'thing' : 'things'} to look at. You can still go ahead.`
  return (
    <section aria-labelledby={id} className={cx('rounded-md border border-line p-3', className)}>
      {/* In a dialog the title is a level 2 heading; the side panel comes right after the page's level 1. */}
      {compact ? (
        <h2 id={id} className="sr-only">
          {title}
        </h2>
      ) : (
        <h3 id={id} className="font-semibold">
          {title}
        </h3>
      )}
      <p aria-live="polite" className="text-sm text-soft">
        {summary}
      </p>
      {problems.length + suggestions.length > 0 && (
        <ul className="mt-2 space-y-2">
          {[...problems, ...suggestions].map((item) => (
            <Row key={item.key} item={item} onFix={onFix} />
          ))}
        </ul>
      )}
      <LinkStatus list={list} />
      {!compact && passed.length > 0 && (
        <details className="mt-2 text-sm">
          <summary className="cursor-pointer text-soft">Passed ({passed.length})</summary>
          <ul className="mt-1 space-y-1">
            {passed.map((item) => (
              <li key={item.key} className="flex gap-2 text-soft">
                <Icon name="check" className="mt-1 text-ok" />
                <span>{item.text}</span>
              </li>
            ))}
          </ul>
        </details>
      )}
    </section>
  )
}

function Row({ item, onFix }: { item: CheckItem; onFix?: (t: FixTarget) => void }) {
  return (
    <li className="flex items-start gap-2">
      <Icon name={item.suggestion ? 'lightbulb-o' : 'exclamation-triangle'} className={cx('mt-1 w-4 shrink-0 text-center', item.suggestion ? 'text-soft' : 'text-warn')} />
      <div className="min-w-0 flex-1">
        {item.suggestion && <span className="sr-only">Suggestion: </span>}
        <span>{item.text}</span>
        {item.quote && (
          <span dir="auto" className="block text-sm wrap-anywhere text-soft">
            “{item.quote}”
          </span>
        )}
        {item.address && <span className="block text-sm wrap-anywhere text-soft">{item.address}</span>}
      </div>
      {onFix && item.fix && (
        <Button size="sm" className="shrink-0" aria-label={`Fix: ${[item.text, item.quote && `“${item.quote}”`, item.address].filter(Boolean).join(' ')}`} onClick={() => onFix(item.fix!)}>
          Fix
        </Button>
      )}
    </li>
  )
}

function LinkStatus({ list }: { list: ChecklistResult }) {
  const { links: state, recheck, skipped, unchecked } = list
  const line = (icon: string | null, text: string, action?: { label: string; onClick: () => void }) => (
    <div className="mt-2 flex flex-wrap items-center gap-x-2 text-sm text-soft">
      {icon && <Icon name={icon} />}
      <span>{text}</span>
      {action && (
        <Button size="sm" variant="ghost" className="text-accent" onClick={action.onClick}>
          {action.label}
        </Button>
      )}
    </div>
  )
  return (
    <div role="status">
      {state.kind === 'checking' && (
        <div className="mt-2 flex items-center gap-2 text-sm text-soft">
          <Spinner /> Checking {state.count === 1 ? 'the link' : `${state.count} links`}…
        </div>
      )}
      {state.kind === 'offline' &&
        line('wifi', state.why === 'computer' ? 'Links are not checked while this computer is offline.' : 'Links are not checked while the site cannot be reached.')}
      {state.kind === 'failed' && line('exclamation-circle', `The links were not checked. ${state.message}`, { label: 'Try again', onClick: recheck })}
      {state.kind === 'done' && <Checked state={state} recheck={recheck} />}
      {state.kind === 'done' && skipped > 0 && line(null, `Only the first ${MAX_LINK_CHECK} links were checked.`)}
      {state.kind === 'done' && unchecked.length > 0 && (
        <details className="mt-1 text-sm text-soft">
          <summary className="cursor-pointer">
            {unchecked.length === 1 ? '1 link was' : `${unchecked.length} links were`} not checked: {unchecked.length === 1 ? 'its site does' : 'their sites do'} not allow checks. They may still work.
          </summary>
          <ul className="mt-1 space-y-0.5 ps-4">
            {unchecked.map((l) => (
              <li key={l.url} dir="auto" className="wrap-anywhere">
                {l.text ? `${l.text}: ` : ''}
                {l.url}
              </li>
            ))}
          </ul>
        </details>
      )}
    </div>
  )
}

/** "Links checked just now", kept up to date while it is shown. */
function Checked({ state, recheck }: { state: Extract<LinkState, { kind: 'done' }>; recheck: () => void }) {
  const [now, setNow] = useState(() => Date.now())
  useEffect(() => {
    const t = setInterval(() => setNow(Date.now()), 30_000)
    return () => clearInterval(t)
  }, [])
  return (
    <div className="mt-2 flex flex-wrap items-center gap-x-2 text-sm text-soft">
      <Icon name="link" />
      <span>Links checked {checkedWhen(state.at, Math.max(now, state.at))}.</span>
      <Button size="sm" variant="ghost" className="text-accent" onClick={recheck}>
        Check again
      </Button>
    </div>
  )
}
