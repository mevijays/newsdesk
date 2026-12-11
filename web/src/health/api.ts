import { profilePath, request, type RequestOptions } from '../api/client'
import { queryString } from '../api/stories'
import type { SiteHealth, SiteStats, SiteUser } from '../api/types'

export type Period = 7 | 30 | 90
export const PERIODS: readonly Period[] = [7, 30, 90]

/** Site figures, read by the service and kept for offline use. Refresh reads the site now. */
export const siteData = {
  health: (profileId: string, refresh = false, o?: RequestOptions) =>
    request<SiteHealth>('GET', `${profilePath(profileId)}/health${queryString({ refresh })}`, undefined, o),
  stats: (profileId: string, days: Period, refresh = false, o?: RequestOptions) =>
    request<SiteStats>('GET', `${profilePath(profileId)}/stats${queryString({ days, refresh })}`, undefined, o),
  /** Needs the site and the NewsDesk plugin; never stored. */
  users: (profileId: string, o?: RequestOptions) =>
    request<SiteUser[] | null>('GET', `${profilePath(profileId)}/users`, undefined, o).then((u) => u ?? []),
}

export const COMPANION_ZIP = '/api/companion.zip'
