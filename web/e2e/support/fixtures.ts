import { test as base, expect, type BrowserContext, type Page } from '@playwright/test'
import { App, LocalAPI, type Profile } from './app.ts'
import { runTag, sitesReady, type Account, type Site } from './env.ts'

export { expect }
export const tag = runTag()

/** A short unique title for something this run creates; always starts with the run tag. */
let counter = 0
export function uniqueTitle(words: string): string {
  counter += 1
  return `${tag} ${Date.now().toString(36)}${counter} ${words}`
}

export interface Desk {
  app: App
  context: BrowserContext
  page: Page
  api: LocalAPI
  /** Profiles connected through the API before the tests, in the order asked for. */
  profiles: Profile[]
}

export const test = base.extend({})

/**
 * For tests that found a bug: skipped as fixme, so the suite stays green, until the bug is fixed.
 * E2E_RUN_FIXME=1 runs them, to see whether a fix works.
 */
export const knownBug: typeof test.fixme = process.env.E2E_RUN_FIXME ? (test as unknown as typeof test.fixme) : test.fixme

/**
 * Starts one app for the tests of a describe block, signs a browser in and connects the
 * given accounts. Tests in the block run in order and share the app.
 */
export function useDesk(accounts: [Site, Account][] = [], opts: { sync?: boolean } = {}): Desk {
  const desk = {} as Desk
  test.describe.configure({ mode: 'serial' })
  test.skip(!sitesReady(), 'test sites are not set up; run test/e2e/seed.sh')
  test.beforeAll(async ({ browser }) => {
    test.setTimeout(600_000)
    desk.app = await App.start()
    const { context, page } = await desk.app.signIn(browser)
    desk.context = context
    desk.page = page
    desk.api = new LocalAPI(context.request)
    desk.profiles = []
    for (const [site, account] of accounts) desk.profiles.push(await desk.api.connect(site, account))
    if (opts.sync !== false) for (const p of desk.profiles) await desk.api.syncNow(p.id, 480_000)
  })
  test.afterAll(async () => {
    await desk.context?.close()
    await desk.app?.stop()
  })
  return desk
}

/** Opens a page of a profile, for example `stories` or `dashboard`. */
export async function openProfile(desk: Desk, profile: Profile, where = 'dashboard') {
  await desk.page.goto(`/p/${profile.id}/${where}`)
}
