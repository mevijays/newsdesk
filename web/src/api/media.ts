import { profilePath, request, type RequestOptions } from './client'
import { queryString } from './stories'
import type { Media, SiteMedia } from './types'

export interface ImageEdit {
  /** Clockwise, applied before the crop. */
  rotate?: 0 | 90 | 180 | 270
  crop?: { x: number; y: number; width: number; height: number }
  maxSide?: number
}
export type MediaPatch = Partial<Pick<Media, 'altText' | 'caption' | 'credit' | 'fileName'>>

interface Page<T> {
  items: T[]
  total: number
}

const at = (id: string) => `/api/media/${encodeURIComponent(id)}`
const paged = <T>(r: { items: T[] | null; total: number }): Page<T> => ({ items: r.items ?? [], total: r.total })

export const media = {
  list: (profileId: string, q: { search?: string; limit?: number; offset?: number }, o?: RequestOptions) =>
    request<Page<Media>>('GET', `${profilePath(profileId)}/media${queryString(q)}`, undefined, o).then(paged),
  upload: (profileId: string, file: File) =>
    request<Media>('POST', `${profilePath(profileId)}/media?fileName=${encodeURIComponent(file.name || 'image')}`, file),
  get: (id: string, o?: RequestOptions) => request<Media>('GET', at(id), undefined, o),
  update: (id: string, patch: MediaPatch) => request<Media>('PATCH', at(id), patch),
  remove: (id: string) => request<void>('DELETE', at(id)),
  edit: (id: string, edit: ImageEdit) => request<Media>('POST', `${at(id)}/edit`, edit),

  searchSite: (profileId: string, search: string, page: number, o?: RequestOptions) =>
    request<Page<SiteMedia>>('GET', `${profilePath(profileId)}/site-media${queryString({ search, page })}`, undefined, o).then(paged),
  importFromSite: (profileId: string, wpId: number) =>
    request<Media>('POST', `${profilePath(profileId)}/site-media/${wpId}/import`),
}

export const MEDIA_PREFIX = 'newsdesk-media://'

export const mediaFile = (id: string, size: 'thumb' | 'full') => `${at(id)}/file?size=${size}`

/** Where the browser can load an image found in a story. Images on the profile's own site go through the service, which keeps them for offline use. */
export function imageUrl(profile: { id: string; siteUrl: string }, src: string): string {
  if (src.startsWith(MEDIA_PREFIX)) return mediaFile(src.slice(MEDIA_PREFIX.length), 'full')
  if (URL.canParse(src) && URL.canParse(profile.siteUrl)) {
    const url = new URL(src)
    if (/^https?:$/.test(url.protocol) && url.host === new URL(profile.siteUrl).host)
      return `${profilePath(profile.id)}/image?url=${encodeURIComponent(src)}`
  }
  return src
}
