import { request, type RequestOptions } from './client'
import type { LinkCheck } from './types'

export const links = {
  /** Checks 1 to MAX_LINK_CHECK links from this computer. 503 offline when it has no connection. */
  check: (urls: string[], opts?: RequestOptions) => request<LinkCheck[]>('POST', '/api/links/check', { urls }, opts),
}
