import { useCallback, useEffect, useState } from 'react'
import { ApiError, errorText } from '../../api/client'
import { links } from '../../api/links'
import type { LinkCheck } from '../../api/types'
import { useOnline } from '../../lib/hooks'
import { useSync } from '../../state/sync'

/** A link checked this recently is not asked again; the note says when it was checked. */
const FRESH_MS = 5 * 60_000
const cache = new Map<string, { check: LinkCheck; at: number }>()

/** Only for tests. */
export const forgetLinkChecks = () => cache.clear()

export type LinkState =
  | { kind: 'none' }
  | { kind: 'offline'; why: 'computer' | 'site' }
  | { kind: 'checking'; count: number }
  | { kind: 'done'; at: number; results: ReadonlyMap<string, LinkCheck> }
  | { kind: 'failed'; message: string }

function fromCache(urls: string[], now: number) {
  const results = new Map<string, LinkCheck>()
  let at = now
  const missing: string[] = []
  for (const url of urls) {
    const hit = cache.get(url)
    if (hit && now - hit.at < FRESH_MS) {
      results.set(url, hit.check)
      at = Math.min(at, hit.at)
    } else missing.push(url)
  }
  return { results, at, missing }
}

/**
 * Checks the links through the service, when this computer is online. `delay` waits for the
 * writer to stop typing first. Results stay a few minutes, so opening the dialog again is instant.
 */
export function useLinkCheck(urls: string[], { delay = 0 }: { delay?: number } = {}) {
  const online = useOnline()
  const { status } = useSync()
  const siteDown = status?.online === false
  const key = urls.join('\n')
  const [state, setState] = useState<LinkState>({ kind: 'none' })
  const [round, setRound] = useState(0)

  useEffect(() => {
    const list = key ? key.split('\n') : []
    if (!list.length) return setState({ kind: 'none' })
    if (!online || siteDown) return setState({ kind: 'offline', why: online ? 'site' : 'computer' })
    const { results, at, missing } = fromCache(list, Date.now())
    if (!missing.length) return setState({ kind: 'done', at, results })
    setState({ kind: 'checking', count: list.length })
    const ctl = new AbortController()
    const timer = setTimeout(async () => {
      try {
        const answers = await links.check(missing, { signal: ctl.signal })
        const now = Date.now()
        for (const a of answers) cache.set(a.url, { check: a, at: now })
        if (!ctl.signal.aborted) setState({ kind: 'done', ...fromCache(list, now) })
      } catch (err) {
        if (ctl.signal.aborted) return
        if (err instanceof ApiError && err.code === 'offline') setState({ kind: 'offline', why: 'computer' })
        else setState({ kind: 'failed', message: errorText(err) })
      }
    }, delay)
    return () => {
      clearTimeout(timer)
      ctl.abort()
    }
  }, [key, online, siteDown, delay, round])

  const recheck = useCallback(() => {
    for (const url of key.split('\n')) cache.delete(url)
    setRound((r) => r + 1)
  }, [key])
  return { state, recheck }
}

/** "just now", "3 minutes ago". */
export function checkedWhen(at: number, now = Date.now()): string {
  const minutes = Math.floor((now - at) / 60_000)
  if (minutes < 1) return 'just now'
  return minutes === 1 ? 'a minute ago' : `${minutes} minutes ago`
}
