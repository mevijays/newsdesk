import { request } from '../api/client'
import type { PostLock } from '../api/types'

const lockPath = (postId: string) => `/api/posts/${encodeURIComponent(postId)}/lock`

/** The companion plugin's routes (package I). */
export const companion = {
  /** Marks the story as being edited here, and says who else has it open on the site. */
  takeLock: (postId: string, signal?: AbortSignal) => request<PostLock>('POST', lockPath(postId), undefined, { signal }),
  lock: (postId: string, signal?: AbortSignal) => request<PostLock>('GET', lockPath(postId), undefined, { signal }),
  /** The plugin file, to hand to the site admin. */
  zipUrl: '/api/companion.zip',
}
