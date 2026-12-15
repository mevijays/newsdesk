import { randomBytes } from 'node:crypto'
import { existsSync, readFileSync } from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

export const webDir = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..', '..')
export const repoDir = path.resolve(webDir, '..')
export const sitesFile = path.join(repoDir, 'test', 'e2e', '.state', 'sites.json')
export const appBinary = process.env.NEWSDESK_E2E_BIN ?? path.join(repoDir, 'bin', 'newsdesk-e2e')

export const AI_URL = process.env.NEWSDESK_E2E_AI_URL ?? 'http://localhost:11435/v1'
export const AI_MODEL = process.env.NEWSDESK_E2E_AI_MODEL ?? 'qwen2.5:1.5b'

/** The tag on every post, image and tag this run creates; set once by the config so workers and teardown share it. */
export function runTag(): string {
  process.env.E2E_RUN_ID ||= randomBytes(3).toString('hex')
  return `e2e-${process.env.E2E_RUN_ID}`
}

export type SiteKey = 'wp72' | 'wp68'
export type Account = 'admin' | 'editor' | 'author' | 'contributor' | 'chief'

export interface Site {
  key: SiteKey
  url: string
  version: string
  container: string
  /** The 7.2 site has the companion plugin; 6.8 does not. */
  hasCompanion: boolean
}

export const SITES: Record<SiteKey, Site> = {
  wp72: { key: 'wp72', url: 'http://localhost:8172', version: '7.2', container: 'newsdesk-e2e-tool72', hasCompanion: true },
  wp68: { key: 'wp68', url: 'http://localhost:8168', version: '6.8', container: 'newsdesk-e2e-tool68', hasCompanion: false },
}
export const BOTH: Site[] = [SITES.wp72, SITES.wp68]

export const sitesReady = () => existsSync(sitesFile)

interface SitesJSON {
  [key: string]: { url: string; appPasswords: Record<string, string> }
}

/**
 * The application password of one test account. Never print, log or assert on the result:
 * it would end up in the report. Only pass it straight to a request or an input.
 */
export function secretFor(site: SiteKey, account: Account): string {
  const all = JSON.parse(readFileSync(sitesFile, 'utf8')) as SitesJSON
  const pw = all[site]?.appPasswords[account]
  if (!pw) throw new Error(`no application password for ${account} on ${site}`)
  return pw
}

/** Every password, for the leak scan of the report and logs. */
export function allSecrets(): string[] {
  if (!sitesReady()) return []
  const all = JSON.parse(readFileSync(sitesFile, 'utf8')) as Record<string, { password?: string; appPasswords?: Record<string, string> }>
  return Object.values(all).flatMap((s) => [s.password ?? '', ...Object.values(s.appPasswords ?? {})]).filter((p) => p.length >= 8)
}
