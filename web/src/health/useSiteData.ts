import { useCallback, useEffect, useRef, useState, type DependencyList } from 'react'
import { ApiError } from '../api/client'

export interface SiteData<T> {
  data: T | undefined
  error: unknown
  /** The first answer for these dependencies is awaited. */
  loading: boolean
  /** Refresh was pressed and the site is being read; the old data stays shown. */
  refreshing: boolean
  refresh: () => void
}

/**
 * Loads figures the service keeps for offline use. Unlike useLive it does not
 * reload on every sync change: the service decides when its copy is too old,
 * and Refresh asks it to read the site now. With everyMs it asks again while
 * the page is visible.
 */
export function useSiteData<T>(load: (refresh: boolean, signal: AbortSignal) => Promise<T>, deps: DependencyList, everyMs = 0): SiteData<T> {
  const key = JSON.stringify(deps)
  const [state, setState] = useState<{ data?: T; error?: unknown; for?: string; refreshing?: boolean }>({})
  const [round, setRound] = useState({ n: 0, refresh: false })
  const loadRef = useRef(load)
  loadRef.current = load

  useEffect(() => {
    const ctl = new AbortController()
    setState((s) => (s.for === key ? { ...s, refreshing: round.refresh } : s))
    loadRef.current(round.refresh, ctl.signal).then(
      (data) => !ctl.signal.aborted && setState({ data, for: key }),
      (error) => !ctl.signal.aborted && setState((s) => ({ data: s.for === key ? s.data : undefined, error, for: key })),
    )
    return () => ctl.abort()
  }, [key, round])

  // A refusal, such as a site without the NewsDesk plugin, does not change by asking again.
  const refused = state.for === key && state.error instanceof ApiError && state.error.status >= 400 && state.error.status < 500
  useEffect(() => {
    if (!everyMs || refused) return
    const timer = setInterval(() => !document.hidden && setRound((r) => ({ n: r.n + 1, refresh: false })), everyMs)
    return () => clearInterval(timer)
  }, [key, everyMs, refused])

  return {
    data: state.for === key ? state.data : undefined,
    error: state.for === key ? state.error : undefined,
    loading: state.for !== key,
    refreshing: state.for === key && !!state.refreshing,
    refresh: useCallback(() => setRound((r) => ({ n: r.n + 1, refresh: true })), []),
  }
}
