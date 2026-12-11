import { useEffect, useState } from 'react'
import { ApiError } from '../api/client'
import type { PostLock, Profile } from '../api/types'
import { useOnline } from '../lib/hooks'
import { useSync } from '../state/sync'
import { companion } from './api'

/** WordPress forgets a lock after 150 seconds; once a minute keeps it. */
export const LOCK_MS = 60_000

/**
 * Keeps WordPress's "being edited" mark on an open story, so that the site's
 * editor shows this writer, and returns who else has it open there. Nothing
 * happens without the companion plugin or while the site does not answer.
 */
export function useEditLock(postId: string, profile: Pick<Profile, 'hasCompanion'>): PostLock | null {
  const online = useOnline()
  const { status } = useSync()
  const reachable = online && status?.online !== false
  const enabled = profile.hasCompanion && reachable
  const [lock, setLock] = useState<PostLock | null>(null)

  useEffect(() => {
    setLock(null)
    if (!enabled) return
    const ctl = new AbortController()
    let timer: ReturnType<typeof setTimeout> | undefined
    async function take() {
      try {
        const next = await companion.takeLock(postId, ctl.signal)
        if (ctl.signal.aborted) return
        setLock(next.known ? next : null)
      } catch (err) {
        if (ctl.signal.aborted) return
        setLock(null)
        // The plugin is gone: the profile learns it and asks no more.
        if (err instanceof ApiError && err.code === 'no_companion') return
      }
      timer = setTimeout(take, LOCK_MS)
    }
    void take()
    return () => {
      ctl.abort()
      clearTimeout(timer)
    }
  }, [postId, enabled])

  return lock
}
