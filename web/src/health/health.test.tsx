import { screen, waitFor, within } from '@testing-library/react'
import { expect, it, vi } from 'vitest'
import type { SiteHealth, SiteStats } from '../api/types'
import { renderApp } from '../test/render'

/** Answers one route of the pretend service differently; everything else goes to the mock. */
function override(path: RegExp, answer: (url: URL) => Response | Promise<Response>) {
  const mock = globalThis.fetch
  vi.stubGlobal('fetch', (input: string, init?: RequestInit) => {
    const url = new URL(String(input), location.origin)
    return path.test(url.pathname) ? Promise.resolve(answer(url)) : mock(input, init)
  })
}

/** The card or section under a heading. */
const cardOf = async (name: string) => (await screen.findByRole('heading', { name })).closest('section')!

const offline = () => Response.json({ error: { code: 'offline', message: 'The site cannot be reached.' } }, { status: 503 })

it('shows software, updates and who is signed in with the NewsDesk plugin', async () => {
  renderApp('/p/p-harbour/health', 'several')
  expect(await screen.findByText(/read through the NewsDesk plugin/)).toBeVisible()
  const software = await cardOf('Software')
  expect(within(software).getByText('7.2 available')).toBeVisible()
  expect(within(software).getByText('8.2.12')).toBeVisible()
  expect(within(software).getByText('6 installed, 4 active')).toBeVisible()

  const plugins = screen.getByRole('table', { name: /Plugins/ })
  const paywall = within(plugins).getByRole('row', { name: /Newsroom Paywall Pro/ })
  expect(within(paywall).getByText('3.5.1 available')).toBeVisible()
  const akismet = within(plugins).getByRole('row', { name: /Akismet/ })
  expect(within(akismet).getByText('Up to date')).toBeVisible()
  // Active ones come first.
  const names = within(plugins).getAllByRole('rowheader').map((c) => c.textContent)
  expect(names.indexOf('Classic Editor')).toBeGreaterThan(names.indexOf('Yoast SEO'))

  const signedIn = await cardOf('Signed in now')
  expect(await within(signedIn).findByText('Rahul Verma')).toBeVisible()
  expect(within(signedIn).getAllByText(/Online now/)).toHaveLength(2)
  expect(within(signedIn).getAllByText(/Signed in, last seen/)).toHaveLength(2)
  expect(screen.queryByRole('link', { name: /Download the NewsDesk plugin/ })).not.toBeInTheDocument()
})

it('explains what an account that is not an administrator cannot see, without errors', async () => {
  renderApp('/p/p-hindi/health', 'several')
  expect(await screen.findByText('Plugins and themes need an administrator account')).toBeVisible()
  expect(screen.queryByRole('table', { name: /Plugins/ })).not.toBeInTheDocument()
  expect(screen.getByRole('table', { name: /Themes/ })).toBeVisible()
  expect(screen.getByText('Shown to administrators')).toBeVisible()
  expect(screen.getByRole('link', { name: /Download the NewsDesk plugin/ })).toHaveAttribute('href', '/api/companion.zip')
  const signedIn = await cardOf('Signed in now')
  expect(await within(signedIn).findByText(/WordPress itself does not tell apps who is signed in/)).toBeVisible()
  expect(screen.queryByRole('alert')).not.toBeInTheDocument()
})

it('never claims plugins are up to date when updates were not checked', async () => {
  const { user } = renderApp('/p/p-harbour/health', 'several')
  const asked: string[] = []
  const health: SiteHealth = {
    takenAt: new Date().toISOString(),
    source: 'rest',
    wpVersion: '6.8.3',
    wpUpdate: '',
    phpVersion: '',
    plugins: [{ slug: 'akismet/akismet', name: 'Akismet', version: '5.5', active: true, update: '' }],
    themes: [{ slug: 'tt5', name: 'TT5', version: '1.3', active: true, update: '' }],
    updatesKnown: false,
    users: null,
    issues: [{ code: 'no_companion', severity: 'warning', title: 'Updates are not checked', detail: 'Off.', fix: '' }],
  }
  override(/\/health$/, (url) => {
    asked.push(url.search)
    return Response.json(health)
  })
  override(/\/users$/, () => Response.json({ error: { code: 'no_companion', message: 'm' } }, { status: 422 }))
  await user.click(await screen.findByRole('button', { name: 'Refresh' }))
  expect(await screen.findByText('read from WordPress.', { exact: false })).toBeVisible()
  expect(within(screen.getByRole('table', { name: /Plugins/ })).getByText('Not known')).toBeVisible()
  expect(screen.queryByText('Up to date')).not.toBeInTheDocument()
  expect(screen.getByText('Updates not fully known')).toBeVisible()
  expect(screen.getByText('More with the NewsDesk plugin')).toBeVisible()
  expect(asked).toContain('?refresh=1')
})

it('shows the last reading when the site does not answer, and says so', async () => {
  renderApp('/p/p-offline/health', 'several')
  expect(await screen.findByText('The site did not answer')).toBeVisible()
  expect(screen.getByText(/As of yesterday/)).toBeVisible()
})

it('says when nothing was read yet and the site does not answer', async () => {
  renderApp('/p/p-harbour/dashboard', 'several')
  override(/\/(health|stats)$/, offline)
  await screen.findByRole('heading', { name: 'Dashboard' })
  expect(await screen.findByText(/has not read its figures yet/)).toBeVisible()
  // The stories on this computer are still counted.
  expect(screen.getByRole('heading', { name: 'On this computer' })).toBeVisible()
  expect(screen.getByRole('link', { name: /Drafts/ })).toBeVisible()
})

it('charts the site figures on the dashboard, by period, with a table for each chart', async () => {
  const { user, calls } = renderApp('/p/p-harbour/dashboard', 'several')
  const card = await cardOf('On the site')
  expect(await within(card).findByText(/^As of today/)).toBeVisible()
  expect(within(card).getByText('Published')).toBeVisible()
  expect(within(card).getByText('Private')).toBeVisible()
  const perDay = within(card).getByRole('table', { name: 'Stories published per day, the last 30 days' })
  expect(within(perDay).getAllByRole('row')).toHaveLength(31)
  expect(within(card).getByRole('figure', { name: 'Published by author, top 10' })).toBeVisible()
  expect(within(card).getAllByRole('img', { name: /Bar chart. Highest:/ })).toHaveLength(3)

  await user.click(within(card).getByRole('radio', { name: '7 days' }))
  const week = await within(card).findByRole('table', { name: 'Stories published per day, the last 7 days' })
  expect(within(week).getAllByRole('row')).toHaveLength(8)
  expect(localStorage.getItem('newsdesk.statsDays')).toBe('7')
  expect(calls.some((c) => c.path.endsWith('/stats?days=7'))).toBe(true)

  await user.click(within(card).getByRole('button', { name: 'Refresh' }))
  await waitFor(() => expect(calls.some((c) => c.path.endsWith('/stats?days=7&refresh=1'))).toBe(true))

  const signedIn = await cardOf('Signed in now')
  expect(within(signedIn).getByText('4 signed in, 2 online now')).toBeVisible()
})

it('leaves out totals the account may not see, and hides who is signed in without the plugin', async () => {
  const { calls } = renderApp('/p/p-hindi/dashboard', 'several')
  expect(await screen.findByText(/Some totals are not shown/)).toBeVisible()
  expect(screen.getByText('Not shown')).toBeVisible()
  await waitFor(() => expect(calls.some((c) => c.path.endsWith('/users'))).toBe(true))
  expect(screen.queryByRole('heading', { name: 'Signed in now' })).not.toBeInTheDocument()
})

it('warns when the oldest days were not counted', async () => {
  renderApp('/p/p-harbour/dashboard', 'several')
  const stats: SiteStats = {
    takenAt: new Date().toISOString(),
    days: 90,
    totals: { publish: 9000 },
    perDay: [{ day: '2026-12-11', count: 0 }],
    perAuthor: [],
    perCategory: [],
    partial: true,
    issues: null,
  }
  override(/\/stats$/, () => Response.json(stats))
  expect(await screen.findByText(/leave out the oldest days/)).toBeVisible()
  expect(screen.getByText('No stories were published in the last 90 days.')).toBeVisible()
})
