import { createContext, use, useCallback, useEffect, useState, type ReactNode } from 'react'
import { ApiError } from '../api/client'
import type { UpdateStatus } from '../api/types'
import { updates } from '../api/updates'
import { useApp } from './app'

/** "absent": this build has no update check (the service answers 404), so nothing is shown. */
export type UpdateView = { kind: 'loading' } | { kind: 'absent' } | { kind: 'ready'; status: UpdateStatus }

interface Updates {
  view: UpdateView
  /** Asks GitHub now. Rejects with the service's error, such as too_soon or offline. */
  check: () => Promise<UpdateStatus>
  /** "Not now" for this version. */
  dismiss: (version: string) => Promise<void>
}

const UpdatesContext = createContext<Updates>({
  view: { kind: 'absent' },
  check: () => Promise.reject(new Error('no UpdatesProvider')),
  dismiss: async () => {},
})

export const useUpdates = () => use(UpdatesContext)

/** How often the page reads what the service knows. Only the service talks to GitHub, at most once a day. */
const RELOAD_MS = 60 * 60 * 1000

export function UpdatesProvider({ children }: { children: ReactNode }) {
  const { settings } = useApp()
  const [view, setView] = useState<UpdateView>({ kind: 'loading' })

  const load = useCallback(async () => {
    try {
      setView({ kind: 'ready', status: await updates.status() })
    } catch (err) {
      if (err instanceof ApiError && err.status === 404) setView({ kind: 'absent' })
      // Otherwise keep what is shown: the notice is never worth an error message.
    }
  }, [])

  // Again when the setting changes: turning it off hides the notice.
  useEffect(() => void load(), [load, settings.checkUpdates])
  useEffect(() => {
    const timer = setInterval(() => void load(), RELOAD_MS)
    return () => clearInterval(timer)
  }, [load])

  const check = useCallback(async () => {
    const status = await updates.check()
    setView({ kind: 'ready', status })
    return status
  }, [])

  const dismiss = useCallback(
    async (version: string) => {
      setView((v) => (v.kind === 'ready' ? { kind: 'ready', status: { ...v.status, dismissed: true } } : v))
      try {
        setView({ kind: 'ready', status: await updates.dismiss(version) })
      } catch {
        void load()
      }
    },
    [load],
  )

  return <UpdatesContext value={{ view, check, dismiss }}>{children}</UpdatesContext>
}

/** The release page, only when it is on GitHub. The service checks this too. */
export const releasePage = (s: UpdateStatus) => (s.url?.startsWith('https://github.com/') ? s.url : undefined)

/** "1.4.0", or "1.4.0 (Monsoon edition)" when the release title says more than the version. */
export function releaseLabel(s: UpdateStatus) {
  const name = s.name?.trim() ?? ''
  const saysMore = /\p{L}/u.test(name.replace(/newsdesk|\bv(?=\d)/giu, ''))
  return saysMore && s.latest ? `${s.latest} (${name})` : (s.latest ?? '')
}
