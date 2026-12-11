import type { Edits } from './fields'

// Emergency copies of text that the service could not store. Each open story screen writes its own
// copy, so a newer screen or a second tab never overwrites one that nobody has looked at yet.

const PREFIX = 'newsdesk.rescue.'

export interface Rescue {
  /** Where it is kept. */
  key: string
  postId: string
  profileId: string
  headline: string
  at: string
  fields: Edits
}

export const rescueKey = (postId: string) =>
  `${PREFIX}${postId}.${Date.now().toString(36)}${Math.random().toString(36).slice(2, 8)}`

/** False when this browser has no room for it. */
export function putRescue(rescue: Rescue): boolean {
  try {
    localStorage.setItem(rescue.key, JSON.stringify(rescue))
    return true
  } catch {
    return false
  }
}

export const dropRescue = (key: string) => localStorage.removeItem(key)

/** Newest first. */
export function listRescues(match: { postId?: string; profileId?: string }): Rescue[] {
  const found: Rescue[] = []
  for (let i = 0; i < localStorage.length; i++) {
    const key = localStorage.key(i)!
    if (!key.startsWith(PREFIX)) continue
    try {
      const r = JSON.parse(localStorage.getItem(key)!) as Rescue
      if (r.fields && (!match.postId || r.postId === match.postId) && (!match.profileId || r.profileId === match.profileId)) found.push(r)
    } catch {
      // Not ours, or damaged. Leave it.
    }
  }
  return found.sort((a, b) => b.at.localeCompare(a.at))
}
