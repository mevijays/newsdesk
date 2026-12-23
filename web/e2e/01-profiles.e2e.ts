// Profiles: create with a pasted application password, test, select, edit, delete; wrong password; site unreachable.
import type { Page } from '@playwright/test'
import { BOTH, secretFor, SITES, type Account, type Site } from './support/env.ts'
import { expect, test, useDesk } from './support/fixtures.ts'

// A failure screenshot could show the pasted password, which the form shows as plain text.
test.use({ screenshot: 'off' })

const host = (site: Site) => new URL(site.url).host

/** From the front page to the password form, as a writer would go. */
async function startConnect(page: Page, address: string) {
  await page.goto('/')
  await page.getByRole('link', { name: 'Create profile' }).click()
  await page.getByLabel('Site address').fill(address)
  await page.getByRole('button', { name: 'Check site' }).click()
}

async function reachPasswordForm(page: Page, site: Site) {
  await startConnect(page, site.url)
  await expect(page.getByText(`${host(site)} is ready to connect.`)).toBeVisible()
  // Connect opens the site's approval page in a new tab; the test pastes a password instead.
  const popup = page.waitForEvent('popup')
  // 7.2 has the plugin, where this is the second choice; 13-plugin covers the first.
  await page.getByRole('button', { name: site.hasCompanion ? 'Connect without the plugin' : 'Connect', exact: true }).click()
  await (await popup).close()
  await expect(page.getByRole('heading', { name: /^Approve NewsDesk/ })).toBeVisible()
  // 7.2 returns the password by itself; 6.8 asks for it. No firewall blocks the return on the test sites.
  await expect(page.getByText(/security settings do not let the approval page return/)).toHaveCount(0)
  const more = page.getByText('Did your site show an error or a password instead?')
  await expect(more).toHaveCount(site.key === 'wp72' ? 1 : 0)
  if (site.key === 'wp72') await more.click()
}

/** Fills the password and always clears it again, so no failure output can carry it. */
async function pastePassword(page: Page, account: string, password: string, then: () => Promise<void>) {
  const field = page.getByLabel('Password made for NewsDesk')
  try {
    await page.getByLabel('Username').fill(account)
    await field.fill(password)
    await page.getByRole('button', { name: 'Finish connecting' }).click()
    await then()
  } finally {
    if (await field.isVisible().catch(() => false)) await field.fill('').catch(() => undefined)
  }
}

for (const site of BOTH) {
  test.describe(`profiles on WordPress ${site.version}`, () => {
    const desk = useDesk()
    const account: Account = site.key === 'wp72' ? 'editor' : 'contributor'
    const label = `Desk ${site.version} ${account}`

    test('a wrong password is refused and nothing is saved', async () => {
      const { page } = desk
      await reachPasswordForm(page, site)
      // Right shape (24 letters and digits), wrong value.
      await pastePassword(page, account, 'abcd'.repeat(6), async () => {
        await expect(page.getByRole('alert')).toBeVisible()
        await expect(page.getByRole('alert')).toContainText(/password|refused|accept/i)
      })
      await expect(page.getByLabel('Password made for NewsDesk')).toBeVisible() // still on the form
      const { items } = await desk.api.call<{ items: unknown[] }>('GET', '/api/profiles')
      expect(items).toHaveLength(0)
    })

    test('a normal account password is caught before it is sent', async () => {
      const { page } = desk
      await reachPasswordForm(page, site)
      await page.getByLabel('Username').fill(account)
      await page.getByLabel('Password made for NewsDesk').fill('my normal password')
      await page.getByRole('button', { name: 'Finish connecting' }).click()
      await expect(page.getByText('This is not the password your site made for NewsDesk.')).toBeVisible()
      await page.getByLabel('Password made for NewsDesk').fill('')
    })

    test('a site that does not answer is explained', async () => {
      const { page } = desk
      await startConnect(page, 'http://localhost:8199')
      await expect(page.getByRole('heading', { name: 'NewsDesk cannot connect to localhost:8199 yet' })).toBeVisible({ timeout: 60_000 })
      await expect(page.getByRole('main')).toContainText('The site did not answer')
      await expect(page.getByRole('button', { name: 'Check again' })).toBeVisible()
      await page.getByRole('button', { name: 'Cancel' }).click()
    })

    test('create a profile with a pasted application password', async () => {
      const { page } = desk
      await reachPasswordForm(page, site)
      await pastePassword(page, account, secretFor(site.key, account), async () => {
        await expect(page.getByRole('heading', { name: 'You are connected' })).toBeVisible()
      })
      await expect(page.getByText(`Signed in to ${host(site)} as ${account}`)).toBeVisible()
      await page.getByLabel('Profile name').fill(label)
      await page.getByRole('button', { name: 'Open profile' }).click()
      await expect(page.getByRole('heading', { name: 'Dashboard', level: 1 })).toBeVisible()
      await expect(page.getByRole('button', { name: `Switch profile. Now open: ${label}` })).toBeVisible()
    })

    test('test the connection, then see it fail while the site is unreachable', async () => {
      const { page, app } = desk
      await page.getByRole('navigation', { name: 'Main' }).getByRole('link', { name: 'Settings' }).click()
      await expect(page.getByText(`Signed in to ${host(site)} as ${account}.`)).toBeVisible()
      await page.getByRole('button', { name: 'Refresh details' }).click()
      await expect(page.getByRole('region', { name: 'Messages' })).toContainText('Account details are up to date')
      app.offline = true
      try {
        await page.getByRole('button', { name: 'Refresh details' }).click()
        await expect(page.getByRole('region', { name: 'Messages' })).toContainText(`${host(site)} is not answering`)
      } finally {
        app.offline = false
      }
    })

    test('edit the name and colour', async () => {
      const { page } = desk
      await page.getByLabel('Profile name').fill(`${label} renamed`)
      await page.getByRole('radio', { name: 'Plum' }).check()
      await page.getByRole('button', { name: 'Save profile' }).click()
      await expect(page.getByRole('button', { name: `Switch profile. Now open: ${label} renamed` })).toBeVisible()
      const { items } = await desk.api.call<{ items: { label: string; color: string }[] }>('GET', '/api/profiles')
      expect(items[0]?.label).toBe(`${label} renamed`)
    })

    test('select between two profiles', async () => {
      const { page } = desk
      const other = site.key === 'wp72' ? SITES.wp68 : SITES.wp72
      const second = await desk.api.connect(other, 'author', `Second ${other.version}`)
      await page.goto('/')
      await expect(page.getByRole('heading', { name: 'Where are you working today?' })).toBeVisible()
      await page.getByRole('button', { name: `Open ${second.label}` }).click()
      await expect(page.getByRole('button', { name: `Switch profile. Now open: ${second.label}` })).toBeVisible()
      await page.getByRole('button', { name: `Switch profile. Now open: ${second.label}` }).click()
      await page.getByRole('menuitem', { name: new RegExp(`${label} renamed`) }).click()
      await expect(page.getByRole('button', { name: `Switch profile. Now open: ${label} renamed` })).toBeVisible()
    })

    test('delete the profile (offline, so the shared password stays on the site)', async () => {
      const { page, app } = desk
      // Deleting online would revoke the test account's application password on the site.
      app.offline = true
      try {
        await page.getByRole('navigation', { name: 'Main' }).getByRole('link', { name: 'Settings' }).click()
        await page.getByRole('button', { name: 'Delete profile' }).click()
        const dialog = page.getByRole('dialog')
        await expect(dialog.getByRole('button', { name: 'Delete profile' })).toBeDisabled()
        await dialog.getByLabel(`Type ${host(site)} to confirm`).fill(host(site))
        await dialog.getByRole('button', { name: 'Delete profile' }).click()
        await expect(page.getByRole('region', { name: 'Messages' })).toContainText('was deleted from this computer')
        await expect(page.getByRole('heading', { name: 'Where are you working today?' })).toBeVisible()
        await expect(page.getByRole('button', { name: `Open ${label} renamed` })).toHaveCount(0)
      } finally {
        app.offline = false
      }
      // The other profile is still there, and the site still accepts the account.
      const { items } = await desk.api.call<{ items: { label: string }[] }>('GET', '/api/profiles')
      expect(items.map((p) => p.label)).not.toContain(`${label} renamed`)
      const again = await desk.api.connect(site, account, 'check')
      expect(again.status).toBe('connected')
    })
  })
}
