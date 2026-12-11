import { ApiError } from '../api/client'
import type { Issue, SiteUser } from '../api/types'
import { siteWhen, type SiteClock } from '../lib/siteTime'

export const totalLabels: [status: string, label: string][] = [
  ['publish', 'Published'],
  ['future', 'Scheduled'],
  ['draft', 'Drafts'],
  ['pending', 'In review'],
  ['private', 'Private'],
]

/** "Sun 6 Dec" for a week, "6 Dec" for longer periods. Days are already in the site's calendar. */
export function dayLabel(day: string, days: number): string {
  const [y, m, d] = day.split('-').map(Number) as [number, number, number]
  const options: Intl.DateTimeFormatOptions = days <= 7 ? { weekday: 'short', day: 'numeric', month: 'short' } : { day: 'numeric', month: 'short' }
  return new Intl.DateTimeFormat(undefined, { ...options, timeZone: 'UTC' }).format(Date.UTC(y, m - 1, d))
}

export const asOf = (takenAt: string, clock: SiteClock) => `As of ${siteWhen(takenAt, clock)}`

/** The service answered with its stored copy because the site did not answer. */
export const isStale = (issues: Issue[] | null) => issues?.[0]?.code === 'unreachable'

/** The service has no copy and the site does not answer. */
export const isOffline = (err: unknown) => err instanceof ApiError && err.code === 'offline'

const FIVE_MINUTES = 5 * 60_000

export function presence(u: SiteUser, clock: SiteClock, now = Date.now()): { online: boolean; text: string } {
  const seen = u.lastSeen ?? u.loginAt
  if (u.lastSeen && now - new Date(u.lastSeen).getTime() <= FIVE_MINUTES) return { online: true, text: 'Online now' }
  return { online: false, text: seen ? `Signed in, last seen ${siteWhen(seen, clock, now)}` : 'Signed in' }
}

/** Online people first, then by the time they were last seen. */
export function byPresence(users: SiteUser[]): SiteUser[] {
  const t = (u: SiteUser) => new Date(u.lastSeen ?? u.loginAt ?? 0).getTime()
  return [...users].sort((a, b) => t(b) - t(a))
}
