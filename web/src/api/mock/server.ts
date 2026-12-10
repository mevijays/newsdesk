import type { Connection, Issue, Profile, Settings, SiteCheck } from '../types'
import * as data from './data'

export type Scenario = 'empty' | 'several' | 'signedout' | 'stopped'

interface State {
  profiles: Profile[]
  settings: Settings
  connections: Record<string, Connection & { host: string; startedAt: number; profileId?: string; color?: string; label?: string }>
  next: number
  scenario: Scenario
}

interface Options {
  scenario?: Scenario
  latency?: number
  /** How long the pretend user takes to approve or decline. */
  approveAfter?: number
  /** Restores a state saved by onChange. */
  saved?: string | null
  onChange?: (state: string) => void
}

class Refused {
  constructor(
    readonly status: number,
    readonly code: string,
    readonly message: string,
    readonly issue?: Issue,
  ) {}
}
const blocked = (issue: Issue) => new Refused(422, issue.code, issue.title, issue)
const notFound = () => new Refused(404, 'not_found', 'That item no longer exists.')

const hostOf = (raw: string) => raw.trim().replace(/^https?:\/\//i, '').split(/[/?#]/)[0]!.toLowerCase()

/** Words in the address choose what the pretend site does. Documented in web/README.md. */
function check(raw: string): SiteCheck {
  const host = hostOf(raw)
  if (!host || /\s/.test(host)) throw new Refused(400, 'invalid', 'That does not look like a web address.')
  const { issues } = data
  if (host.includes('blocked')) return data.siteCheck(host, { issues: [issues.appPasswordsOff] })
  if (host.includes('offline')) return data.siteCheck(host, { siteName: '', issues: [issues.unreachable] })
  if (host.includes('insecure')) return data.siteCheck(host, { issues: [issues.insecure, issues.oldWordPress] })
  if (host.includes('warning')) return data.siteCheck(host, { issues: [issues.oldWordPress, issues.noUpload] })
  if (host.includes('manual')) return data.siteCheck(host, { autoReturn: false, wpVersion: '6.8' })
  if (host.includes('hindi')) return data.siteCheck(host, { siteName: 'जनपद समाचार' })
  return data.siteCheck(host)
}

/** A stand-in for the Go service, as a replacement for fetch. It keeps the rules in contracts/openapi.yaml. */
export function createMockFetch({ scenario = 'empty', latency = 250, approveAfter = 4000, saved, onChange }: Options = {}): typeof fetch {
  const state: State = saved
    ? JSON.parse(saved)
    : {
        profiles: scenario === 'several' ? data.severalProfiles() : [],
        settings: { ...data.defaultSettings },
        connections: {},
        next: 1,
        scenario,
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
    if (p) Object.assign(p, { user, status: 'connected' })
    else {
      const siteName = c.check!.siteName
      p = data.profile(`p-${state.next++}`, c.host, { label: c.label || siteName, siteName, color: c.color || '', user })
      state.profiles.unshift(p)
    }
    c.state = 'complete'
    c.profile = p
  }

  const view = (id: string): Connection => {
    const { id: cid, state: s, mode, authorizeUrl, check: site, profile, issue } = state.connections[id]!
    return { id: cid, state: s, mode, authorizeUrl, check: site, profile, issue }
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
    const mode = site.autoReturn ? 'auto' : 'manual'
    const { url, ...rest } = body
    state.connections[id] = {
      ...rest,
      id,
      state: 'pending',
      mode,
      authorizeUrl: `${location.origin}/mock-site?mode=${mode}`,
      check: site,
      host: hostOf(url),
      startedAt: Date.now(),
    }
    return view(id)
  }

  const manual = (id: string, body: { username: string; appPassword: string }) => {
    if (!state.connections[id]) throw notFound()
    if (body.username.toLowerCase().includes('wrong')) throw blocked(data.issues.badCredentials)
    complete(id, body.username)
    return view(id)
  }

  const refresh = (id: string) => {
    const p = find(id)
    if (p.siteUrl.includes('offline')) throw new Refused(503, 'offline', 'The site is not reachable.')
    return p.status === 'needs_reconnect' ? p : Object.assign(p, { wpVersion: '7.2' })
  }

  const changeSettings = (patch: Partial<Settings>) => {
    if ('aiKeySet' in patch || 'activeProfileId' in patch) throw new Refused(400, 'invalid', 'That setting cannot be changed here.')
    return Object.assign(state.settings, patch)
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

  const routes: [string, RegExp, (id: string, body: any) => unknown][] = [
    ['GET', /^bootstrap$/, () => ({ version: '0.1.0-mock', profiles: state.profiles, settings: state.settings })],
    ['GET', /^profiles$/, () => ({ items: state.profiles })],
    ['POST', /^profiles\/check$/, (_, b) => check(b.url)],
    ['POST', /^profiles\/connect$/, (_, b) => connect(b)],
    ['GET', /^profiles\/connect\/([^/]+)$/, poll],
    ['DELETE', /^profiles\/connect\/([^/]+)$/, (id) => void delete state.connections[id]],
    ['POST', /^profiles\/connect\/([^/]+)\/manual$/, manual],
    ['PATCH', /^profiles\/([^/]+)$/, (id, b) => Object.assign(find(id), b)],
    ['DELETE', /^profiles\/([^/]+)$/, remove],
    ['POST', /^profiles\/([^/]+)\/activate$/, activate],
    ['POST', /^profiles\/([^/]+)\/refresh$/, refresh],
    ['GET', /^settings$/, () => state.settings],
    ['PATCH', /^settings$/, (_, b) => changeSettings(b)],
    ['POST', /^app\/quit$/, () => void (state.scenario = 'stopped')],
  ]

  return async (input, init) => {
    const method = init?.method ?? 'GET'
    const path = new URL(String(input), location.origin).pathname.replace(/^\/api\//, '')
    const slow = path === 'profiles/check' ? 4 : 1
    await new Promise((r) => setTimeout(r, latency * slow))
    init?.signal?.throwIfAborted()
    if (state.scenario === 'stopped') throw new TypeError('Failed to fetch')
    try {
      if (state.scenario === 'signedout') throw new Refused(401, 'session_required', 'Open NewsDesk again.')
      if (method !== 'GET' && new Headers(init?.headers).get('X-NewsDesk') !== '1')
        throw new Refused(403, 'bad_origin', 'The X-NewsDesk header is missing.')
      for (const [m, pattern, handle] of routes) {
        const match = m === method && pattern.exec(path)
        if (!match) continue
        const result = handle(match[1] ?? '', init?.body ? JSON.parse(String(init.body)) : {})
        onChange?.(JSON.stringify(state))
        return result === undefined ? new Response(null, { status: 204 }) : Response.json(result)
      }
      throw notFound()
    } catch (err) {
      if (!(err instanceof Refused)) throw err
      const { status, code, message, issue } = err
      return Response.json({ error: { code, message, issue } }, { status })
    }
  }
}
