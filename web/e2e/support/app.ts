import { spawn, type ChildProcess } from 'node:child_process'
import { existsSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import path from 'node:path'
import type { APIRequestContext, Browser, BrowserContext, Page } from '@playwright/test'
import { appBinary, secretFor, type Account, type Site } from './env.ts'

interface RunInfo {
  pid: number
  port: number
  secret: string
}

/** Profile as the local API returns it; only the fields tests use. */
export interface Profile {
  id: string
  label: string
  siteUrl: string
  status: string
  hasCompanion: boolean
  timezone: string
  user: { name: string; slug?: string; capabilities?: Record<string, boolean> }
}

export interface SyncStatus {
  online: boolean
  syncing: boolean
  lastSyncAt: string | null
  queued: number
  attention: number
}

export const sleep = (ms: number) => new Promise((r) => setTimeout(r, ms))

/**
 * One running copy of the test build with its own temporary data folder. Never the user's
 * NewsDesk: the folder is fresh and the build keeps its master key in that folder.
 */
export class App {
  private constructor(
    readonly home: string,
    readonly info: RunInfo,
    private proc: ChildProcess,
  ) {}

  get origin() {
    return `http://127.0.0.1:${this.info.port}`
  }

  static async start(): Promise<App> {
    if (!existsSync(appBinary)) throw new Error(`${appBinary} is missing; run make e2e-build`)
    const home = mkdtempSync(path.join(tmpdir(), 'newsdesk-e2e-'))
    const proc = spawn(appBinary, ['--serve'], {
      env: { ...process.env, NEWSDESK_HOME: home },
      stdio: ['ignore', 'ignore', 'pipe'],
    })
    let stderr = ''
    proc.stderr?.on('data', (d) => (stderr += String(d)))
    const runFile = path.join(home, 'run.json')
    const deadline = Date.now() + 60_000
    while (Date.now() < deadline) {
      if (proc.exitCode !== null) break
      if (existsSync(runFile)) {
        try {
          const info = JSON.parse(readFileSync(runFile, 'utf8')) as RunInfo
          if (info.port && info.secret) return new App(home, info, proc)
        } catch {
          // written atomically, but be patient anyway
        }
      }
      await sleep(100)
    }
    proc.kill('SIGKILL')
    rmSync(home, { recursive: true, force: true })
    throw new Error(`NewsDesk did not start: ${stderr.slice(0, 500)}`)
  }

  private async control(method: string, p: string): Promise<Response> {
    return fetch(this.origin + p, { method, headers: { Authorization: `Bearer ${this.info.secret}` } })
  }

  /** A new browser context signed in to this app, the way the launcher does it. */
  async signIn(browser: Browser): Promise<{ context: BrowserContext; page: Page }> {
    const context = await browser.newContext({ baseURL: this.origin })
    const page = await context.newPage()
    await this.openWithToken(page)
    return { context, page }
  }

  async openWithToken(page: Page) {
    const res = await this.control('POST', '/control/launch-token')
    if (!res.ok) throw new Error(`launch token: ${res.status}`)
    const { token } = (await res.json()) as { token: string }
    await page.goto(`/launch?t=${encodeURIComponent(token)}`)
  }

  set offline(on: boolean) {
    const f = path.join(this.home, 'TEST-ONLY-offline')
    if (on) writeFileSync(f, '')
    else rmSync(f, { force: true })
  }

  get offline() {
    return existsSync(path.join(this.home, 'TEST-ONLY-offline'))
  }

  log(): string {
    try {
      return readFileSync(path.join(this.home, 'logs', 'newsdesk.log'), 'utf8')
    } catch {
      return ''
    }
  }

  /** Quits and removes the data folder. Safe to call twice and after a crash. */
  async stop() {
    if (this.proc.exitCode === null) {
      await this.control('POST', '/control/quit').catch(() => undefined)
      const deadline = Date.now() + 20_000
      while (this.proc.exitCode === null && Date.now() < deadline) await sleep(100)
      if (this.proc.exitCode === null) this.proc.kill('SIGKILL')
    }
    rmSync(this.home, { recursive: true, force: true })
  }
}

/** Calls to the local API from a signed-in context, with the headers the UI sends. */
export class LocalAPI {
  constructor(private req: APIRequestContext) {}

  async call<T>(method: string, p: string, body?: unknown): Promise<T> {
    const res = await this.req.fetch(p, {
      method,
      headers: method === 'GET' ? {} : { 'X-NewsDesk': '1', 'Content-Type': 'application/json' },
      data: body === undefined ? undefined : JSON.stringify(body),
    })
    const text = await res.text()
    if (!res.ok()) throw new Error(`${method} ${p}: ${res.status()} ${text.slice(0, 300)}`)
    return (text ? JSON.parse(text) : undefined) as T
  }

  /** Connects a profile with a pasted application password, without the UI. */
  async connect(site: Site, account: Account, label?: string): Promise<Profile> {
    const c = await this.call<{ id: string }>('POST', '/api/profiles/connect', { url: site.url, label: label ?? `${site.version} ${account}` })
    const done = await this.call<{ state: string; profile?: Profile }>('POST', `/api/profiles/connect/${c.id}/manual`, {
      username: account,
      appPassword: secretFor(site.key, account),
    })
    if (done.state !== 'complete' || !done.profile) throw new Error(`connect ${account} on ${site.version}: ${done.state}`)
    return done.profile
  }

  syncStatus(profileId: string) {
    return this.call<SyncStatus>('GET', `/api/profiles/${profileId}/sync`)
  }

  /** Starts a sync and waits until it has finished with nothing left to send. */
  async syncNow(profileId: string, timeoutMs = 240_000) {
    const before = (await this.syncStatus(profileId)).lastSyncAt
    await this.call('POST', `/api/profiles/${profileId}/sync`)
    const deadline = Date.now() + timeoutMs
    while (Date.now() < deadline) {
      const s = await this.syncStatus(profileId)
      if (s.lastSyncAt && s.lastSyncAt !== before && !s.syncing && s.queued === 0) return s
      await sleep(1000)
    }
    throw new Error('sync did not finish')
  }

  /** Waits until the outbox is empty, for example after coming back online. */
  async waitSent(profileId: string, timeoutMs = 240_000) {
    const deadline = Date.now() + timeoutMs
    while (Date.now() < deadline) {
      const s = await this.syncStatus(profileId)
      if (s.queued === 0 && !s.syncing) return s
      await sleep(1000)
    }
    throw new Error('the outbox was not sent')
  }

  async outbox(profileId: string) {
    return this.call<{ items: { postId: string; state: string; lastError: string }[] }>('GET', `/api/profiles/${profileId}/outbox`)
  }
}
