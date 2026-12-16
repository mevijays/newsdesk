import { request } from './client'
import type { UpdateStatus } from './types'

export const updates = {
  /** What is known; asks GitHub nothing. 404 when this build has no update check. */
  status: () => request<UpdateStatus>('GET', '/api/updates'),
  /** Asks GitHub now. 409 updates_off, 429 too_soon (within a minute), 503 offline. */
  check: () => request<UpdateStatus>('POST', '/api/updates/check'),
  /** "Not now": hidden for this version and older ones. */
  dismiss: (version: string) => request<UpdateStatus>('POST', '/api/updates/dismiss', { version }),
}
