import { stories } from '../api/stories'
import type { Post } from '../api/types'
import { StorySaver } from './saver'

// Open stories live here rather than in a screen, so leaving a screen never stops a save.

const savers = new Map<string, StorySaver>()
const listeners = new Set<() => void>()
let snapshot: StorySaver[] = []

const notify = () => {
  snapshot = [...savers.values()]
  listeners.forEach((fn) => fn())
}

export function saverFor(post: Post): StorySaver {
  let saver = savers.get(post.id)
  if (!saver) {
    saver = new StorySaver(post, { get: stories.get, save: stories.save })
    savers.set(post.id, saver)
    // Forgotten once everything is saved and no screen shows it; kept again when a screen attaches,
    // which matters when React mounts a screen twice.
    const s = saver
    s.subscribe(() => {
      if (s.isStopped) return
      const keep = s.unsaved || s.getView().save.kind !== 'saved' || s.attached
      if (keep && !savers.has(post.id)) savers.set(post.id, s)
      else if (!keep && savers.get(post.id) === s) savers.delete(post.id)
      notify()
    })
    notify()
  }
  return saver
}

/** An open saver that may still hold unsaved text. */
export const openSaver = (id: string) => savers.get(id)

export const subscribeSavers = (fn: () => void) => {
  listeners.add(fn)
  return () => void listeners.delete(fn)
}
export const allSavers = () => snapshot

/** Only for tests. */
export const forgetSavers = () => {
  savers.forEach((s) => s.stop())
  savers.clear()
  notify()
}

let watching = false
/** Saves on the way out and warns before a tab with unsaved text closes. */
export function watchPage() {
  if (watching) return
  watching = true
  const leave = () => savers.forEach((s) => s.leave())
  window.addEventListener('pagehide', leave)
  document.addEventListener('visibilitychange', () => document.hidden && leave())
  window.addEventListener('beforeunload', (e) => {
    leave()
    if ([...savers.values()].some((s) => s.unsaved)) e.preventDefault()
  })
}
