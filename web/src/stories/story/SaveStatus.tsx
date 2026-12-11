import type { SaveState } from '../saver'
import { Icon, Spinner } from '../../ui'

const time = (at: number) => {
  const d = new Date(at)
  const clock = d.toLocaleTimeString(undefined, { hour: 'numeric', minute: '2-digit' })
  return d.toDateString() === new Date().toDateString() ? clock : `${d.toLocaleDateString(undefined, { day: 'numeric', month: 'short' })}, ${clock}`
}

/** Where the writer's text is. Problems are announced; the routine "saving" is not. */
export function SaveStatus({ state, onRetry }: { state: SaveState; onRetry: () => void }) {
  switch (state.kind) {
    case 'saving':
      return (
        <span className="flex items-center gap-1.5 text-sm text-faint">
          <Spinner /> Saving
        </span>
      )
    case 'saved':
      return (
        <span className="flex items-center gap-1.5 text-sm text-faint">
          <Icon name="check" />
          <span>
            Saved <span className="max-sm:hidden">on this computer</span> <span className="whitespace-nowrap">{time(state.at)}</span>
          </span>
        </span>
      )
    case 'clash':
      return (
        <span role="alert" className="flex items-center gap-1.5 text-sm font-semibold text-danger">
          <Icon name="exclamation-triangle" /> Not saved: changed in another window
        </span>
      )
    case 'failed':
      return (
        <span role="alert" className="flex flex-wrap items-center gap-x-2 text-sm text-danger">
          <span className="font-semibold">
            <Icon name="exclamation-circle" /> Not saved: {state.stopped ? 'NewsDesk is not answering' : state.message}
          </span>
          <span className="text-soft">
            {state.kept ? 'Your text is kept in this browser.' : 'Do not close this tab.'} {state.stopped && 'Trying again…'}
          </span>
          {!state.stopped && (
            <button type="button" onClick={onRetry} className="font-semibold text-accent underline underline-offset-3">
              Try again
            </button>
          )}
        </span>
      )
  }
}
