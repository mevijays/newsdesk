// Dashboard counts against wp-cli, and site health as administrator and editor, with and without
// the NewsDesk plugin.
import type { Locator } from '@playwright/test'
import { BOTH, SITES } from './support/env.ts'
import { expect, test, useDesk } from './support/fixtures.ts'
import { statusCounts, wp, wpJSON } from './support/wp.ts'

/** The value of a term in a description list, such as "Published" in the dashboard's site totals. */
const definition = (scope: Locator, term: string) => scope.getByRole('term').filter({ hasText: new RegExp(`^${term}$`) }).locator('xpath=following-sibling::dd[1]')

for (const site of BOTH) {
  test.describe(`dashboard on WordPress ${site.version}`, () => {
    const desk = useDesk([[site, 'editor']])

    test('site totals and local counts equal what WordPress has', async () => {
      const { page } = desk
      await page.goto(`/p/${desk.profiles[0]!.id}/dashboard`)
      const main = page.getByRole('main')
      // Other test suites may add posts to the shared sites at the same time: read both sides again until they agree.
      await expect(async () => {
        await main.getByRole('button', { name: 'Refresh' }).click()
        const want = await statusCounts(site)
        const shown: Record<string, string> = {}
        for (const [term, status] of [
          ['Published', 'publish'],
          ['Scheduled', 'future'],
          ['Drafts', 'draft'],
          ['In review', 'pending'],
          ['Private', 'private'],
        ] as const) {
          shown[status] = (await definition(main, term).innerText()).trim()
          expect(shown[status], term).toBe(String(want[status] ?? 0))
        }
      }).toPass({ timeout: 120_000, intervals: [5_000] })

      await desk.api.syncNow(desk.profiles[0]!.id)
      await page.reload()
      const want = await statusCounts(site)
      const local = main.getByRole('list').first()
      await expect(local.getByRole('link', { name: `Drafts ${want.draft ?? 0}` })).toBeVisible()
      await expect(local.getByRole('link', { name: `In review ${want.pending ?? 0}` })).toBeVisible()
      await expect(local.getByRole('link', { name: `Scheduled ${want.future ?? 0}` })).toBeVisible()
      await expect(local.getByRole('link', { name: `Published ${want.publish ?? 0}` })).toBeVisible()
      for (const chart of ['Stories published per day', 'Published by author', 'Published by category'])
        await expect(main.getByRole('figure', { name: new RegExp(chart) })).toBeVisible()
    })
  })
}

test.describe('site health on WordPress 7.2 with the plugin', () => {
  const site = SITES.wp72
  // 0: admin, 1: editor
  const desk = useDesk(
    [
      [site, 'admin'],
      [site, 'editor'],
    ],
    { sync: false },
  )

  test('as administrator: versions, plugins, themes and who is signed in', async () => {
    const { page } = desk
    await page.goto(`/p/${desk.profiles[0]!.id}/health`)
    const main = page.getByRole('main')
    await expect(main).toContainText('read through the NewsDesk plugin.')
    const plugins = await wpJSON<{ status: string }[]>(site, 'plugin', 'list', '--fields=name,status')
    const themes = await wpJSON<{ name: string }[]>(site, 'theme', 'list', '--fields=name')
    const php = await wp(site, 'eval', 'echo PHP_VERSION;')
    await expect(definition(main, 'WordPress')).toContainText(site.version)
    await expect(definition(main, 'PHP')).toHaveText(php)
    await expect(definition(main, 'Plugins')).toHaveText(`${plugins.length} installed, ${plugins.filter((p) => p.status === 'active').length} active`)
    await expect(main.getByRole('heading', { name: `Themes (${themes.length})` })).toBeVisible()
    await expect(main.getByRole('table', { name: /Plugins/ }).getByRole('row')).toHaveCount(plugins.length + 1)
    await expect(main.getByRole('heading', { name: 'Signed in now' })).toBeVisible()
    await expect(main.getByText('The NewsDesk plugin shows this only to accounts that may manage users')).toHaveCount(0)
  })

  test('as editor: what WordPress allows, with the reason', async () => {
    const { page } = desk
    await page.goto(`/p/${desk.profiles[1]!.id}/health`)
    const main = page.getByRole('main')
    await expect(definition(main, 'Plugins')).toHaveText('Shown to administrators')
    await expect(main.getByRole('heading', { name: /Plugins and themes need an administrator account/ })).toBeVisible()
    await expect(main).toContainText('The NewsDesk plugin shows this only to accounts that may manage users, usually administrators.')
  })
})

test.describe('site health on WordPress 6.8 without the plugin', () => {
  const site = SITES.wp68
  const desk = useDesk([[site, 'admin']], { sync: false })

  test('shows what WordPress gives and what the plugin would add', async () => {
    const { page } = desk
    await page.goto(`/p/${desk.profiles[0]!.id}/health`)
    const main = page.getByRole('main')
    await expect(main).toContainText('read from WordPress.')
    await expect(definition(main, 'WordPress')).toContainText(site.version)
    const plugins = await wpJSON<{ status: string }[]>(site, 'plugin', 'list', '--fields=name,status')
    await expect(definition(main, 'Plugins')).toHaveText(`${plugins.length} installed, ${plugins.filter((p) => p.status === 'active').length} active`)
    await expect(main.getByText('More with the NewsDesk plugin')).toBeVisible()
    await expect(main.getByRole('button', { name: /Download the NewsDesk plugin/ }).or(main.getByRole('link', { name: /Download the NewsDesk plugin/ }))).toBeVisible()
    await expect(main).toContainText('WordPress itself does not tell apps who is signed in. The NewsDesk plugin adds this.')
  })
})
