import { toSiteInput } from '../../lib/siteTime'
import type { Issue, Profile, SiteComponent, SiteHealth, SiteStats, SiteUser } from '../types'
import type { MockContext, MockRoute } from './m3'
import { Refused } from './newsroom'
import { statsDays } from './rules'

/*
 * Mock routes of package K: site health, statistics and signed-in users.
 *
 * - The Harbour Post (or an address with "companion"): the NewsDesk plugin, with updates and people signed in.
 * - Hindi site (accounts that cannot edit others' stories): no plugin list, as for an editor or writer.
 * - Other connected sites: an administrator without the plugin; updates only with "Check wordpress.org" on.
 * - Hill Gazette: the site does not answer; the copy read yesterday is shown.
 * - The "offline" flag: no site answers; nothing was read yet, so nothing is shown.
 * - "large" flag: 90 days are only partly counted.
 */

const MINUTE = 60_000
const ago = (minutes: number) => new Date(Date.now() - minutes * MINUTE).toISOString()

const warning = (code: string, title: string, detail: string, fix = ''): Issue => ({ code, severity: 'warning', title, detail, fix })
const getPlugin = 'An administrator of the site can install the NewsDesk plugin. Download it from NewsDesk under Site health.'
const notes = {
  stale: warning('unreachable', 'The site did not answer', 'NewsDesk could not reach the site just now. What you see was read earlier; the time is shown.', 'Check the internet connection, then press Refresh.'),
  admin: warning(
    'not_permitted',
    'Plugins and themes need an administrator account',
    'WordPress shows the list of plugins and themes, and their updates, only to administrators. Your account can write and publish, which is all NewsDesk needs. The active theme is shown when WordPress allows it.',
    'To see them here, connect a second profile to this site with an administrator account.',
  ),
  php: warning('no_companion', 'PHP version not known', 'WordPress does not tell apps which PHP version the site runs. The NewsDesk plugin does.', getPlugin),
  users: warning('no_companion', 'Who is signed in needs the NewsDesk plugin', 'WordPress itself does not tell apps who is signed in. The free NewsDesk plugin adds this.', getPlugin),
  updatesOff: warning(
    'no_companion',
    'Updates are not checked',
    'Without the NewsDesk plugin, NewsDesk can compare versions with wordpress.org, but that sends the names of your plugins there, so it is off.',
    'Install the NewsDesk plugin (it also sees updates for paid plugins), or turn on "Check wordpress.org for updates" in Settings.',
  ),
  premium: warning(
    'no_companion',
    'Some updates are not known',
    '1 plugin or theme is not on wordpress.org, often because they are paid ones: Newsroom Paywall Pro. NewsDesk cannot tell whether they have updates.',
    'The NewsDesk plugin reads the site’s own update list, which includes paid plugins.',
  ),
  hidden: warning('not_permitted', 'Some totals are not shown', 'Your account may not count private stories on this site, so those totals are left out.', 'An editor or administrator account sees every total.'),
}

/** updateKnown: whether the update shown, or none, is known. The service decides it per component. */
const plugin = (slug: string, name: string, version: string, active: boolean, update = '', updateKnown = true): SiteComponent => ({ slug, name, version, active, update, updateKnown })

function plugins(withUpdates: 'all' | 'org' | 'none'): SiteComponent[] {
  const org = withUpdates !== 'none'
  return [
    // A paid plugin: only the site's own update list (the NewsDesk plugin) knows its updates.
    plugin('newsroom-paywall-pro/paywall', 'Newsroom Paywall Pro', '3.4.0', true, withUpdates === 'all' ? '3.5.1' : '', withUpdates === 'all'),
    plugin('wordpress-seo/wp-seo', 'Yoast SEO', '24.1', true, org ? '24.3' : '', org),
    plugin('akismet/akismet', 'Akismet Anti-spam: Spam Protection', '5.7.2', true, '', org),
    plugin('classic-editor/classic-editor', 'Classic Editor', '1.6.7', false, '', org),
    plugin('hello', 'Hello Dolly', '1.7.2', false, '', org),
    // NewsDesk knows the newest version of its own plugin.
    ...(withUpdates === 'all' ? [plugin('newsdesk-companion/newsdesk-companion', 'NewsDesk Companion', '1.0.0', true, '1.1.0')] : []),
  ]
}

const themes = (org: boolean): SiteComponent[] => [
  plugin('newsline', 'Newsline', '2.3.1', true, org ? '2.4.0' : '', org),
  plugin('twentytwentyfive', 'Twenty Twenty-Five', '1.3', false, org ? '1.6' : '', org),
]

type Kind = 'companion' | 'admin' | 'limited'

function kindOf(p: Profile): Kind {
  // Not Profile.hasCompanion: other mock files set it for their own scenarios, which would make these change.
  if (p.id === 'p-harbour' || p.siteUrl.includes('companion')) return 'companion'
  return p.user.capabilities.edit_others_posts && p.id !== 'p-hindi' ? 'admin' : 'limited'
}

function readHealth(p: Profile, checkOrg: boolean): SiteHealth {
  const base = { takenAt: new Date().toISOString(), wpVersion: '7.1', users: null }
  switch (kindOf(p)) {
    case 'companion':
      return { ...base, source: 'companion', wpUpdate: '7.2', phpVersion: '8.2.12', plugins: plugins('all'), themes: themes(true), updatesKnown: true, users: users(p), issues: [] }
    case 'admin':
      return {
        ...base,
        source: 'rest',
        wpUpdate: checkOrg ? '7.2' : '',
        phpVersion: '',
        plugins: plugins(checkOrg ? 'org' : 'none'),
        themes: themes(checkOrg),
        updatesKnown: false,
        issues: [notes.php, notes.users, checkOrg ? notes.premium : notes.updatesOff],
      }
    case 'limited':
      return {
        ...base,
        source: 'rest',
        wpUpdate: checkOrg ? '7.2' : '',
        phpVersion: '',
        plugins: null,
        themes: themes(checkOrg).filter((t) => t.active),
        updatesKnown: false,
        issues: [notes.php, notes.admin, notes.users, ...(checkOrg ? [] : [notes.updatesOff])],
      }
  }
}

function users(p: Profile): SiteUser[] {
  const user = (id: number, displayName: string, roles: string[], seenMinutesAgo: number, sessions = 1): SiteUser => ({
    id,
    displayName,
    roles,
    avatarUrl: '',
    lastSeen: ago(seenMinutesAgo),
    loginAt: ago(seenMinutesAgo + 95),
    sessions,
  })
  return [
    user(p.user.id, p.user.displayName, ['editor'], 0),
    user(12, 'Rahul Verma', ['author'], 3, 2),
    user(15, 'Priya Nair', ['author'], 42),
    user(1, 'Site admin', ['administrator'], 190),
  ]
}

/** A number from 0 to 1 that is always the same for the same text. */
function noise(text: string): number {
  let h = 2166136261
  for (const c of text) h = Math.imul(h ^ c.charCodeAt(0), 16777619)
  return ((h >>> 0) % 1000) / 1000
}

function readStats(ctx: MockContext, p: Profile, days: number): SiteStats {
  const desk = ctx.desk(p.id)
  const today = toSiteInput(Date.now(), p).slice(0, 10)
  const [y, m, d] = today.split('-').map(Number) as [number, number, number]
  const perDay = Array.from({ length: days }, (_, i) => {
    const date = new Date(Date.UTC(y, m - 1, d - days + 1 + i))
    const weekend = date.getUTCDay() === 0 || date.getUTCDay() === 6
    const day = date.toISOString().slice(0, 10)
    return { day, count: Math.round(noise(p.id + day) * (weekend ? 4 : 11)) }
  })
  const published = perDay.reduce((n, x) => n + x.count, 0)
  const partial = days === 90 && ctx.flags.includes('large')

  const names = [...new Set(desk.posts.map((x) => x.authorName).filter(Boolean))]
  const authors = (names.length ? names : [p.user.displayName]).map((name, i) => ({ id: i + 1, name, weight: 1 + noise(name) * 3 }))
  const cats = desk.terms.filter((t) => t.taxonomy === 'category').map((t) => ({ id: t.wpId, name: t.name, weight: 0.5 + noise(t.name) * 4 }))
  const spread = (list: { id: number; name: string; weight: number }[]) => {
    const sum = list.reduce((n, x) => n + x.weight, 0)
    return list
      .map((x) => ({ id: x.id, name: x.name, count: Math.round((published * x.weight) / sum) }))
      .filter((x) => x.count > 0)
      .sort((a, b) => b.count - a.count || a.name.localeCompare(b.name))
  }

  const local = (status: string) => desk.posts.filter((x) => x.status === status).length
  const seesPrivate = !!p.user.capabilities.edit_others_posts
  const totals: Record<string, number> = { publish: 1480 + published, future: local('future') + 2, draft: local('draft') + 9, pending: local('pending') + 3 }
  if (seesPrivate) totals.private = 4
  return {
    takenAt: new Date().toISOString(),
    days,
    totals,
    perDay,
    perAuthor: spread(authors),
    perCategory: spread(cats),
    partial,
    issues: seesPrivate ? [] : [notes.hidden],
  }
}

export function healthRoutes(ctx: MockContext): MockRoute[] {
  const kept = new Map<string, { data: SiteHealth | SiteStats; at: number }>()

  /** Like the service: a fresh enough copy, else the site, else the copy with a note. */
  function cached<T extends SiteHealth | SiteStats>(id: string, kind: string, refresh: boolean, maxAge: number, read: () => T): T {
    const p = ctx.profile(id)
    let copy = kept.get(`${id}:${kind}`)
    if (!copy && id === 'p-offline') {
      // The Hill Gazette was read yesterday, before it went quiet.
      const at = Date.now() - 26 * 60 * MINUTE
      copy = { data: { ...read(), takenAt: new Date(at).toISOString(), users: null }, at }
    }
    if (copy && !refresh && Date.now() - copy.at < maxAge) return copy.data as T
    if (!ctx.reachable(id) || p.status === 'needs_reconnect') {
      const why =
        p.status === 'needs_reconnect'
          ? { ...warning('bad_credentials', 'Connect to this site again', 'NewsDesk cannot sign in to this site with the password it has.', 'Open the profile settings and connect again.'), severity: 'error' as const }
          : notes.stale
      if (copy) return { ...copy.data, issues: [why, ...(copy.data.issues ?? [])] } as T
      if (p.status === 'needs_reconnect') throw new Refused(422, why.code, why.detail, why)
      throw new Refused(503, 'offline', 'The site cannot be reached. Check the internet connection and try again.')
    }
    const data = read()
    kept.set(`${id}:${kind}`, { data: 'users' in data ? { ...data, users: null } : data, at: Date.now() })
    return data
  }

  return [
    ['GET', /^profiles\/([^/]+)\/health$/, (id, _, q) => cached(id, 'health', q.has('refresh'), 60 * MINUTE, () => readHealth(ctx.profile(id), ctx.settings().checkWordPressOrg))],
    [
      'GET',
      /^profiles\/([^/]+)\/stats$/,
      (id, _, q) => {
        const days = statsDays(q)
        return cached(id, `stats:${days}`, q.has('refresh'), 15 * MINUTE, () => readStats(ctx, ctx.profile(id), days))
      },
    ],
    [
      'GET',
      /^profiles\/([^/]+)\/users$/,
      (id) => {
        const p = ctx.profile(id)
        if (!ctx.reachable(id)) throw new Refused(503, 'offline', 'The site cannot be reached. Check the internet connection and try again.')
        if (kindOf(p) !== 'companion') throw new Refused(422, 'no_companion', notes.users.detail, notes.users)
        return users(p)
      },
    ],
  ]
}
