import { createContext, use, useCallback, useEffect, useRef, useState, type DependencyList, type ReactNode } from 'react'
import { ApiError, APP_STOPPED } from '../api/client'
import { sync } from '../api/stories'
import type { SyncStatus } from '../api/types'

const VISIBLE_MS = 3000
const HIDDEN_MS = 30_000

interface SyncInfo {
  status: SyncStatus | null
  /** The service itself does not answer. */
  stopped: boolean
  /** Different whenever stories, images or the outbox may have changed. */
  change: string
  syncNow: () => Promise<void>
  /** Asks again at once, after this page changed something. */
  poke: () => void
}

const SyncContext = createContext<SyncInfo>({ status: null, stopped: false, change: '', syncNow: async () => {}, poke: () => {} })
export const useSync = () => use(SyncContext)

/** One poller per open profile, shared by every screen. */
export function SyncProvider({ profileId, children }: { profileId: string; children: ReactNode }) {
  const [status, setStatus] = useState<SyncStatus | null>(null)
  const [stopped, setStopped] = useState(false)
  const askRef = useRef<() => void>(() => {})

  useEffect(() => {
    let timer: ReturnType<typeof setTimeout> | undefined
    let asking = false
    let gone = false
    async function ask() {
      if (asking || gone) return
      asking = true
      clearTimeout(timer)
      try {
        const next = await sync.status(profileId)
        if (gone) return
        setStatus((s) => (s && JSON.stringify(s) === JSON.stringify(next) ? s : next))
        setStopped(false)
      } catch (err) {
        if (!gone && err instanceof ApiError && err.code === APP_STOPPED) setStopped(true)
      } finally {
        asking = false
        if (!gone) timer = setTimeout(ask, document.hidden ? HIDDEN_MS : VISIBLE_MS)
      }
    }
    askRef.current = () => void ask()
    const visible = () => !document.hidden && void ask()
    document.addEventListener('visibilitychange', visible)
    void ask()
    return () => {
      gone = true
      clearTimeout(timer)
      document.removeEventListener('visibilitychange', visible)
    }
  }, [profileId])

  const poke = useCallback(() => askRef.current(), [])
  const syncNow = useCallback(async () => {
    await sync.now(profileId)
    poke()
  }, [profileId, poke])

  return (
    <SyncContext value={{ status, stopped, change: status?.change ?? '', syncNow, poke }}>{children}</SyncContext>
  )
}

export interface Live<T> {
  data: T | undefined
  error: unknown
  /** True while the first answer for these dependencies is awaited. Later reloads keep showing the old data. */
  loading: boolean
  reload: () => void
}

/** Loads data, and loads it again whenever the sync status says something changed. */
export function useLive<T>(load: (signal: AbortSignal) => Promise<T>, deps: DependencyList): Live<T> {
  const { change } = useSync()
  const [state, setState] = useState<{ data?: T; error?: unknown; for?: string }>({})
  const [round, setRound] = useState(0)
  const key = JSON.stringify(deps)
  const loadRef = useRef(load)
  loadRef.current = load

  useEffect(() => {
    const ctl = new AbortController()
    loadRef.current(ctl.signal).then(
      (data) => !ctl.signal.aborted && setState({ data, for: key }),
      (error) => !ctl.signal.aborted && setState((s) => ({ ...s, error, for: key })),
    )
    return () => ctl.abort()
  }, [key, change, round])

  return {
    data: state.data,
    error: state.for === key ? state.error : undefined,
    loading: state.for !== key,
    reload: useCallback(() => setRound((r) => r + 1), []),
  }
}
