// Times are stored in UTC and shown on the clock of the site, which may differ from this computer's.

export interface SiteClock {
  /** IANA name, or "" when the site uses a fixed offset. */
  timezone: string
  /** Hours; used when timezone is "" or unknown to this browser. */
  gmtOffset: number
}

const HOUR = 3_600_000
const MINUTE = 60_000

const known = new Map<string, boolean>()
function hasZone(name: string): boolean {
  if (!name) return false
  let ok = known.get(name)
  if (ok === undefined) {
    try {
      new Intl.DateTimeFormat('en', { timeZone: name })
      ok = true
    } catch {
      ok = false
    }
    known.set(name, ok)
  }
  return ok
}

/** Creating a formatter is slow enough to notice in long lists. */
const formatters = new Map<string, Intl.DateTimeFormat>()
function formatter(locale: string | undefined, options: Intl.DateTimeFormatOptions) {
  const key = `${locale}${JSON.stringify(options)}`
  let f = formatters.get(key)
  if (!f) formatters.set(key, (f = new Intl.DateTimeFormat(locale, options)))
  return f
}

/** How far the site's clock is ahead of UTC at this moment, in milliseconds. */
export function offsetAt(clock: SiteClock, at: number): number {
  if (!hasZone(clock.timezone)) return clock.gmtOffset * HOUR
  const parts = formatter('en-US', {
    timeZone: clock.timezone,
    hourCycle: 'h23',
    year: 'numeric',
    month: 'numeric',
    day: 'numeric',
    hour: 'numeric',
    minute: 'numeric',
    second: 'numeric',
  }).formatToParts(at)
  const n = (type: string) => Number(parts.find((p) => p.type === type)!.value)
  const shown = Date.UTC(n('year'), n('month') - 1, n('day'), n('hour'), n('minute'), n('second'))
  return shown - Math.floor(at / 1000) * 1000
}

/** What the site's clock shows, as "2026-12-11T06:00" for a date and time field. */
export function toSiteInput(at: string | number | Date, clock: SiteClock): string {
  const t = new Date(at).getTime()
  return new Date(t + offsetAt(clock, t)).toISOString().slice(0, 16)
}

/**
 * The moment the site's clock shows this, or null when it is not a date.
 * When clocks jump forward, a skipped time moves to after the jump, as in WordPress.
 * When they go back, the first of the two moments is used.
 */
export function fromSiteInput(value: string, clock: SiteClock): Date | null {
  const shown = Date.parse(`${value}Z`)
  if (!/^\d{4}-\d\d-\d\dT\d\d:\d\d$/.test(value) || Number.isNaN(shown)) return null
  const before = offsetAt(clock, shown - 24 * HOUR)
  const after = offsetAt(clock, shown + 24 * HOUR)
  const fits = [shown - before, shown - after].filter((t) => t + offsetAt(clock, t) === shown)
  return new Date(fits.length ? Math.min(...fits) : shown - before)
}

type Style = 'full' | 'short' | 'time' | 'day'
const styles: Record<Style, Intl.DateTimeFormatOptions> = {
  full: { weekday: 'long', day: 'numeric', month: 'long', year: 'numeric', hour: 'numeric', minute: '2-digit' },
  short: { day: 'numeric', month: 'short', year: 'numeric', hour: 'numeric', minute: '2-digit' },
  time: { hour: 'numeric', minute: '2-digit' },
  day: { weekday: 'short', day: 'numeric', month: 'short' },
}

export function formatSite(at: string | number | Date, clock: SiteClock, style: Style = 'short'): string {
  const t = new Date(at).getTime()
  return hasZone(clock.timezone)
    ? formatter(undefined, { ...styles[style], timeZone: clock.timezone }).format(t)
    : formatter(undefined, { ...styles[style], timeZone: 'UTC' }).format(t + clock.gmtOffset * HOUR)
}

const dayNumber = (t: number, clock: SiteClock) => Math.floor((t + offsetAt(clock, t)) / (24 * HOUR))

/** "today, 10:42", "tomorrow, 06:00", "Sat, 12 Dec, 06:00" or a full date, by the site's clock. */
export function siteWhen(at: string | number | Date, clock: SiteClock, now = Date.now()): string {
  const t = new Date(at).getTime()
  const days = dayNumber(t, clock) - dayNumber(now, clock)
  const time = formatSite(t, clock, 'time')
  const word = { '-1': 'yesterday', '0': 'today', '1': 'tomorrow' }[String(days)]
  if (word) return `${word}, ${time}`
  return Math.abs(days) < 180 ? `${formatSite(t, clock, 'day')}, ${time}` : formatSite(t, clock)
}

/** "Asia/Kolkata" or "UTC+5:30". */
export function zoneName(clock: SiteClock): string {
  if (hasZone(clock.timezone)) return clock.timezone.replaceAll('_', ' ')
  const minutes = Math.round(Math.abs(clock.gmtOffset) * 60)
  const rest = minutes % 60
  return `UTC${clock.gmtOffset < 0 ? '−' : '+'}${Math.floor(minutes / 60)}${rest ? `:${String(rest).padStart(2, '0')}` : ''}`
}

/** The same moment on this computer's clock, or null when both clocks agree. */
export function localTimeIfDifferent(at: string | number | Date, clock: SiteClock): string | null {
  const d = new Date(at)
  if (offsetAt(clock, d.getTime()) === -d.getTimezoneOffset() * MINUTE) return null
  return formatter(undefined, { weekday: 'short', day: 'numeric', month: 'short', hour: 'numeric', minute: '2-digit' }).format(d)
}

export interface QuickTime {
  label: string
  /** For a date and time field, by the site's clock. */
  value: string
}

/** Times newsrooms often choose. All lie at least ten minutes ahead. */
export function quickTimes(clock: SiteClock, now = Date.now()): QuickTime[] {
  const today = dayNumber(now, clock)
  const on = (day: number, time: string) => `${new Date(day * 24 * HOUR).toISOString().slice(0, 10)}T${time}`
  const weekday = new Date(today * 24 * HOUR).getUTCDay()
  const inAnHour = Math.ceil((now + HOUR) / (5 * MINUTE)) * 5 * MINUTE
  const all: QuickTime[] = [
    { label: 'In an hour', value: toSiteInput(inAnHour, clock) },
    { label: 'Today 18:00', value: on(today, '18:00') },
    { label: 'Tomorrow 6:00', value: on(today + 1, '06:00') },
    { label: 'Tomorrow 9:00', value: on(today + 1, '09:00') },
  ]
  const toMonday = (8 - weekday) % 7 || 7
  if (toMonday > 1) all.push({ label: 'Monday 6:00', value: on(today + toMonday, '06:00') })
  return all.filter((q) => fromSiteInput(q.value, clock)!.getTime() >= now + 10 * MINUTE)
}
