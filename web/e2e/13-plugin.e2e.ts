// Connecting through the NewsDesk plugin on a site whose firewall blocks the REST API, as some hosts do:
// get a code from the real page in wp-admin, pair, test, sync, be disconnected by the site, reconnect.
import { readFileSync } from 'node:fs'
import { createServer, request, type Server } from 'node:http'
import type { AddressInfo } from 'node:net'
import type { Page } from '@playwright/test'
import { SITES, sitesFile } from './support/env.ts'
import { expect, test, uniqueTitle, useDesk } from './support/fixtures.ts'
import { postsTitled, wp } from './support/wp.ts'

// A failure screenshot could show a connection code.
test.use({ screenshot: 'off' })

const site = SITES.wp72

/** What reached the firewall and was refused. */
const refused: string[] = []

/** A web application firewall in front of the site. The plugin's own address is all it lets through for apps. */
function firewall(): Server {
  return createServer((req, res) => {
    const url = req.url ?? '/'
    const app = !req.headers.cookie // browsers signed in to wp-admin may use the REST API, as with real rules
    if ((app && /^\/wp-json|rest_route=/.test(url)) || /xmlrpc\.php|authorize-application|[?&]author=/.test(url) || req.headers.authorization) {
      refused.push(url)
      res.writeHead(403, { Server: 'Firewall' }).end()
      return
    }
    const up = request({ host: '127.0.0.1', port: new URL(site.url).port, path: url, method: req.method, headers: req.headers }, (r) => {
      res.writeHead(r.statusCode ?? 502, r.headers)
      r.pipe(res)
    })
    up.on('error', () => res.destroy())
    req.pipe(up)
  })
}

/** Signs in to WordPress in the tab NewsDesk opened and returns a new code. */
async function codeFrom(tab: Page): Promise<string> {
  const create = tab.getByRole('button', { name: 'Create a connection code' })
  await expect(tab.locator('#user_login').or(create)).toBeVisible() // the tab starts out blank
  if (await tab.locator('#user_login').isVisible()) {
    const all = JSON.parse(readFileSync(sitesFile, 'utf8')) as Record<string, { password: string }>
    await tab.locator('#user_login').fill('editor')
    await tab.locator('#user_pass').fill(all[site.key]!.password)
    await tab.locator('#wp-submit').click()
  }
  await create.click()
  const field = tab.getByLabel('Copy this code and paste it in NewsDesk on your computer.')
  await expect(field).toBeVisible()
  return field.inputValue()
}

test.describe('the NewsDesk plugin behind a firewall', () => {
  const desk = useDesk()
  let server: Server
  let address = ''
  let profileId = ''

  test.beforeAll(async () => {
    server = firewall()
    await new Promise<void>((done) => server.listen(0, '127.0.0.1', done))
    address = `http://localhost:${(server.address() as AddressInfo).port}`
  })
  test.afterAll(async () => {
    server?.closeAllConnections()
    server?.close()
    await wp(site, 'eval', 'foreach ( NewsDesk_Companion_Devices::all() as $d ) { NewsDesk_Companion_Devices::remove( $d->id ); }')
  })

  test('connects with a code where the ordinary way is blocked', async () => {
    const { page } = desk
    await page.goto('/')
    await page.getByRole('link', { name: 'Create profile' }).click()
    await page.getByLabel('Site address').fill(address)
    await page.getByRole('button', { name: 'Check site' }).click()
    await expect(page.getByRole('button', { name: 'Get a connection code' })).toBeVisible()
    expect(refused.length).toBeGreaterThan(0)
    await expect(page.getByRole('button', { name: 'Connect without the plugin' })).toHaveCount(0)

    const popup = page.waitForEvent('popup')
    await page.getByRole('button', { name: 'Get a connection code' }).click()
    const tab = await popup
    const code = await codeFrom(tab)
    await tab.close()
    expect(code.startsWith('newsdesk1.')).toBe(true)
    await page.getByLabel('Connection code').fill(code)
    await page.getByRole('button', { name: 'Finish connecting' }).click()
    await expect(page.getByRole('heading', { name: 'You are connected' })).toBeVisible()
    await expect(page.getByText('The connection works.')).toBeVisible()
    await page.getByRole('button', { name: 'Open profile' }).click()
    await expect(page.getByRole('heading', { name: 'Dashboard', level: 1 })).toBeVisible()
    const { items } = await desk.api.call<{ items: { id: string; connection: string }[] }>('GET', '/api/profiles')
    expect(items).toHaveLength(1)
    expect(items[0]!.connection).toBe('plugin')
    profileId = items[0]!.id
    // The code and the key stay out of the log.
    expect(desk.app.log()).not.toContain(code)
    expect(desk.app.log()).not.toContain('newsdesk-device.')
  })

  test('sends a story and reads the site', async () => {
    const before = refused.length
    const title = uniqueTitle('प्लगइन से खबर')
    const post = await desk.api.call<{ id: string; revision: number }>('POST', `/api/profiles/${profileId}/posts`, {
      title,
      content: '<!-- wp:paragraph --><p>A <a href="https://example.com/?a=1&amp;b=2">link</a> &amp; हिन्दी</p><!-- /wp:paragraph -->',
    })
    await desk.api.call('POST', `/api/posts/${post.id}/submit`, { revision: post.revision, status: 'draft' })
    await desk.api.waitSent(profileId)
    await desk.api.syncNow(profileId)
    const [sent] = await postsTitled(site, title)
    expect(sent?.post_status).toBe('draft')
    expect(refused.length).toBe(before) // nothing went the blocked way
  })

  test('is disconnected on the site and connects again with a new code', async () => {
    const { page } = desk
    await wp(site, 'eval', 'foreach ( NewsDesk_Companion_Devices::all() as $d ) { NewsDesk_Companion_Devices::remove( $d->id ); }')
    await page.goto(`/p/${profileId}/settings`)
    await expect(page.getByText('Connected through the NewsDesk plugin on the site.')).toBeVisible()
    await page.getByRole('button', { name: 'Test site connection' }).click()
    await expect(page.getByText('This computer is no longer connected to the site')).toBeVisible()
    await page.getByRole('main').getByRole('link', { name: 'Reconnect', exact: true }).first().click()
    const popup = page.waitForEvent('popup')
    await page.getByRole('button', { name: 'Get a connection code' }).click()
    const tab = await popup
    const code = await codeFrom(tab)
    await tab.close()
    await page.getByLabel('Connection code').fill(code)
    await page.getByRole('button', { name: 'Finish connecting' }).click()
    await expect(page.getByRole('heading', { name: 'You are connected again' })).toBeVisible()
    await expect(page.getByText('The connection works.')).toBeVisible()
  })
})
