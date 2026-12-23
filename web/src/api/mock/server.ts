import type { Connection, Issue, Profile, Settings, SiteCheck } from '../types'
import * as data from './data'
import { aiRoutes } from './ai'
import { companionRoutes } from './companion'
import { healthRoutes } from './health'
import type { MockContext } from './m3'
import { m4Routes } from './m4'
import { newsroom, Refused, seedDesk, type Desk, type Flag, type Hooks } from './newsroom'
import { reviewRoutes } from './review'
import { updateRoutes } from './updates'
import * as R from './rules'

export type Scenario = 'empty' | 'several' | 'signedout' | 'stopped'
export type { Flag }

interface State {
  profiles: Profile[]
  settings: Settings
  connections: Record<string, Connection & { host: string; startedAt: number; profileId?: string; color?: string; label?: string }>
  next: number
  scenario: Scenario
  flags: Flag[]
  desks: Record<string, Desk>
  startedAt: number
}

interface Options {
  scenario?: Scenario
  latency?: number
  /** How long the pretend user takes to approve or decline. */
  approveAfter?: number
  /** Restores a state saved by onChange. */
  saved?: string | null
  onChange?: (state: string) => void
  /** Simulations, see web/README.md. */
  flags?: Flag[]
  hooks?: Hooks
}
const MOCK_VERSION = '1.2.0'
const blocked = (issue: Issue) => new Refused(422, issue.code, issue.title, issue)
const notFound = () => new Refused(404, 'not_found', 'That item no longer exists.')

const hostOf = (raw: string) => raw.trim().replace(/^https?:\/\//i, '').split(/[/?#]/)[0]!.toLowerCase()

/** Words in the address choose what the pretend site does. Documented in web/README.md. */
function check(raw: unknown): SiteCheck {
  const host = hostOf(R.siteAddress(raw))
  if (!host || /\s/.test(host)) throw new Refused(400, 'invalid', 'That does not look like a web address.')
  const { issues } = data
  if (host.includes('nowayin')) return data.siteCheck(host, { issues: [issues.restBlocked] })
  if (host.includes('pluginonly')) return data.siteCheck(host, { authorizeUrl: '', autoReturn: false })
  if (host.includes('blocked')) return data.siteCheck(host, { issues: [issues.appPasswordsOff] })
  if (host.includes('offline')) return data.siteCheck(host, { siteName: '', issues: [issues.unreachable] })
  if (host.includes('insecure')) return data.siteCheck(host, { issues: [issues.insecure, issues.oldWordPress] })
  if (host.includes('warning')) return data.siteCheck(host, { issues: [issues.oldWordPress, issues.noUpload] })
  if (host.includes('manual')) return data.siteCheck(host, { autoReturn: false, wpVersion: '6.8' })
  if (host.includes('hindi')) return data.siteCheck(host, { siteName: 'जनपद समाचार' })
  return data.siteCheck(host)
}

/** A stand-in for the Go service, as a replacement for fetch. It keeps the rules in contracts/openapi.yaml. */
export function createMockFetch({ scenario = 'empty', latency = 250, approveAfter = 4000, saved, onChange, flags = [], hooks = {} }: Options = {}): typeof fetch {
  const state: State = saved
    ? JSON.parse(saved)
    : {
        profiles: scenario === 'several' ? data.severalProfiles() : [],
        settings: { ...data.defaultSettings },
        connections: {},
        next: 1,
        scenario,
        flags,
        desks: {},
        startedAt: Date.now(),
      }

  const find = (id: string) => {
    const p = state.profiles.find((x) => x.id === id)
    if (!p) throw notFound()
    return p
  }

  const complete = (id: string, username?: string) => {
    const c = state.connections[id]!
    const writer = /warning|writer|hindi/.test(c.host)
    const name = c.host.includes('hindi') ? 'क्षितिज द्विवेदी' : 'Asha Menon'
    const user = data.user(name, username ?? 'asha', writer ? data.writerCaps : data.editorCaps)
    let p = state.profiles.find((x) => x.id === c.profileId)
    // As the service: a reconnect takes what the site has now, the NewsDesk plugin included.
    const { hasCompanion } = c.check!
    if (p) Object.assign(p, { user, status: 'connected', connection: 'password', hasCompanion })
    else {
      const siteName = c.check!.siteName
      p = data.profile(`p-${state.next++}`, c.host, { label: c.label || siteName, siteName, color: c.color || '', user, hasCompanion })
      state.profiles.unshift(p)
    }
    c.state = 'complete'
    c.profile = p
  }

  const view = (id: string): Connection => {
    const { id: cid, state: s, mode, authorizeUrl, manualUrl, returnBlocked, check: site, profile, issue } = state.connections[id]!
    return { id: cid, state: s, mode, authorizeUrl, manualUrl, returnBlocked, check: site, profile, issue }
  }

  const poll = (id: string) => {
    const c = state.connections[id]
    if (!c) throw notFound()
    if (c.state === 'pending' && Date.now() - c.startedAt >= approveAfter) {
      if (c.host.includes('rejected')) c.state = 'rejected'
      else if (c.host.includes('expired')) c.state = 'expired'
      else if (c.host.includes('failed')) {
        c.state = 'failed'
        c.issue = data.issues.headerStripped
      } else if (c.mode === 'auto' && !c.host.includes('waiting')) complete(id)
    }
    return view(id)
  }

  const connect = (body: { url: string; profileId?: string; color?: string; label?: string }) => {
    const site = check(body.url)
    const problem = site.issues.find((i) => i.severity === 'error')
    if (problem) throw blocked(problem)
    const id = `c-${state.next++}`
    // A host with "firewall" refuses approval links that return to NewsDesk.
    const returnBlocked = site.autoReturn && hostOf(body.url).includes('firewall')
    const mode = site.autoReturn && !returnBlocked ? 'auto' : 'manual'
    const { url, ...rest } = body
    const manualUrl = `${location.origin}/mock-site?mode=manual`
    state.connections[id] = {
      ...rest,
      id,
      state: 'pending',
      mode,
      authorizeUrl: `${location.origin}/mock-site?mode=${mode}`,
      manualUrl,
      ...(returnBlocked && { returnBlocked }),
      check: site,
      host: hostOf(url),
      startedAt: Date.now(),
    }
    return view(id)
  }

  const manual = (id: string, raw: unknown) => {
    const body = R.manualSignIn(raw)
    if (!state.connections[id]) throw notFound()
    if (body.username.toLowerCase().includes('wrong')) throw blocked(data.issues.badCredentials)
    complete(id, body.username)
    return view(id)
  }

  const pair = (raw: unknown) => {
    const body = R.connectionCode(raw)
    const [prefix, site = '', secret = ''] = body.code.split('.')
    let host = ''
    try {
      host = hostOf(atob(site.replace(/-/g, '+').replace(/_/g, '/')))
    } catch {
      // not a code
    }
    if (prefix !== 'newsdesk1' || !host || !secret || secret.includes('used')) throw blocked(data.issues.badCode)
    const wanted = body.profileId ? find(body.profileId).siteUrl : body.url
    if (wanted && hostOf(wanted) !== host) throw blocked(data.issues.differentSite)
    const id = `c-${state.next++}`
    state.connections[id] = {
      id, state: 'pending', mode: 'plugin', authorizeUrl: '', manualUrl: '', profileId: body.profileId, color: body.color, label: body.label,
      check: data.siteCheck(host, { hasCompanion: true }), host, startedAt: Date.now(),
    }
    complete(id)
    const p = state.connections[id]!.profile!
    Object.assign(p, { connection: 'plugin', restUrl: `https://${host}/?newsdesk-gateway=/` })
    return view(id)
  }

  /** A host with "nopictures" has a firewall that refuses uploads. */
  const testConnection = (id: string) => {
    const p = find(id)
    if (p.connection !== 'plugin') throw new Refused(400, 'invalid', 'Only sites connected through the NewsDesk plugin can be tested.')
    const bad = p.siteUrl.includes('nopictures')
    return {
      checks: [
        { id: 'read', ok: true, issue: null },
        { id: 'story', ok: true, issue: null },
        { id: 'image', ok: !bad, issue: bad ? data.issues.pictureBlocked : null },
      ],
    }
  }

  const refresh = (id: string) => {
    const p = find(id)
    if (p.siteUrl.includes('offline')) throw new Refused(503, 'offline', 'The site is not reachable.')
    return p.status === 'needs_reconnect' ? p : Object.assign(p, { wpVersion: '7.2', hasCompanion: data.siteCheck(hostOf(p.siteUrl)).hasCompanion || p.hasCompanion })
  }

  const changeSettings = (patch: unknown) => {
    return Object.assign(state.settings, R.settingsPatch(patch))
  }

  const activate = (id: string) => {
    const p = Object.assign(find(id), { lastUsedAt: new Date().toISOString() })
    state.profiles = [p, ...state.profiles.filter((x) => x !== p)]
    state.settings.activeProfileId = id
    return p
  }

  const remove = (id: string) => {
    const p = find(id)
    state.profiles = state.profiles.filter((x) => x !== p)
    return { revoked: p.status === 'connected' && !p.siteUrl.includes('offline') }
  }

  const desk = (profileId: string) => (state.desks[profileId] ??= seedDesk(find(profileId), state.flags))
  const writing = newsroom(desk, find, state.flags, () => state.settings.missedSchedule, hooks)
  /** With the flaky simulation the service stops answering for half a minute, 20 seconds after the start. */
  const pausedNow = () => state.flags.includes('flaky') && Date.now() - state.startedAt > 20_000 && Date.now() - state.startedAt < 50_000

  const m3: MockContext = {
    desk,
    profile: find,
    settings: () => state.settings,
    flags: state.flags,
    reachable: (id) => !state.flags.includes('offline') && !find(id).siteUrl.includes('offline'),
  }
  const routes: [string, RegExp, (id: string, body: any, query: URLSearchParams, id2: string) => unknown][] = [
    ...aiRoutes(m3),
    ...reviewRoutes(m3),
    ...healthRoutes(m3),
    ...companionRoutes(m3),
    ...m4Routes(m3),
    ...updateRoutes(m3, MOCK_VERSION),
    ...writing,
    ['GET', /^bootstrap$/, () => ({ version: MOCK_VERSION, profiles: state.profiles, settings: state.settings })],
    ['GET', /^profiles$/, () => ({ items: state.profiles })],
    ['POST', /^profiles\/check$/, (_, b) => check(b.url)],
    ['POST', /^profiles\/connect$/, (_, b) => connect(b)],
    ['POST', /^profiles\/pair$/, (_, b) => pair(b)],
    ['POST', /^profiles\/([^/]+)\/test$/, testConnection],
    ['GET', /^profiles\/connect\/([^/]+)$/, poll],
    ['DELETE', /^profiles\/connect\/([^/]+)$/, (id) => void delete state.connections[id]],
    ['POST', /^profiles\/connect\/([^/]+)\/manual$/, manual],
    ['PATCH', /^profiles\/([^/]+)$/, (id, b) => Object.assign(find(id), R.profilePatch(b))],
    ['DELETE', /^profiles\/([^/]+)$/, remove],
    ['POST', /^profiles\/([^/]+)\/activate$/, activate],
    ['POST', /^profiles\/([^/]+)\/refresh$/, refresh],
    ['GET', /^settings$/, () => state.settings],
    ['PATCH', /^settings$/, (_, b) => changeSettings(b)],
    ['POST', /^app\/quit$/, () => void (state.scenario = 'stopped')],
  ]

  // Ten thousand stories do not fit in the browser's session storage. They are made again on reload.
  const save = () => {
    try {
      onChange?.(JSON.stringify(state))
    } catch {
      /* too big */
    }
  }

  return async (input, init) => {
    const method = init?.method ?? 'GET'
    const url = new URL(String(input), location.origin)
    const path = url.pathname.replace(/^\/api\//, '')
    const slow = path === 'profiles/check' ? 4 : 1
    await new Promise((r) => setTimeout(r, latency * slow))
    init?.signal?.throwIfAborted()
    if (state.scenario === 'stopped' || pausedNow()) throw new TypeError('Failed to fetch')
    try {
      if (state.scenario === 'signedout') throw new Refused(401, 'session_required', 'Open NewsDesk again.')
      if (method !== 'GET' && new Headers(init?.headers).get('X-NewsDesk') !== '1')
        throw new Refused(403, 'bad_origin', 'The X-NewsDesk header is missing.')
      for (const [m, pattern, handle] of routes) {
        const match = m === method && pattern.exec(path)
        if (!match) continue
        const body = init?.body instanceof Blob ? init.body : init?.body ? JSON.parse(String(init.body)) : {}
        const result = await handle(match[1] ?? '', body, url.searchParams, match[2] ?? '')
        save()
        if (result instanceof Response) return result // a stream, such as an AI rewrite
        return result === undefined ? new Response(null, { status: method === 'DELETE' ? 204 : 202 }) : Response.json(result, { status: method === 'POST' && /\/(posts|media)$|duplicate$/.test(path) ? 201 : 200 })
      }
      throw notFound()
    } catch (err) {
      if (!(err instanceof Refused)) throw err
      const { status, code, message, issue } = err
      return Response.json({ error: { code, message, issue } }, { status })
    }
  }
}
