import { act, render, screen, waitFor, within } from '@testing-library/react'
import { expect, it, vi } from 'vitest'
import { CrashScreen } from './shell/CrashScreen'
import { renderApp } from './test/render'

it('welcomes the user on first launch', async () => {
  renderApp()
  expect(await screen.findByRole('heading', { name: /Connect your news site/ })).toBeVisible()
  expect(screen.getByRole('link', { name: 'Create profile' })).toHaveAttribute('href', '/connect')
})

it('replaces everything when the session has ended', async () => {
  renderApp('/', 'signedout')
  expect(await screen.findByRole('heading', { name: 'Open NewsDesk again' })).toBeVisible()
})

it('ends the session in the middle of work too', async () => {
  const { user } = renderApp('/p/p-harbour/settings', 'several')
  const dark = await screen.findByRole('radio', { name: 'Dark' })
  vi.stubGlobal('fetch', async () =>
    Response.json({ error: { code: 'session_required', message: 'm' } }, { status: 401 }),
  )
  await user.click(dark)
  expect(await screen.findByRole('heading', { name: 'Open NewsDesk again' })).toBeVisible()
  expect(screen.queryByRole('navigation')).not.toBeInTheDocument()
})

it('offers a retry when the service does not answer', async () => {
  renderApp('/', 'stopped')
  expect(await screen.findByRole('button', { name: 'Try again' })).toBeVisible()
})

it('shows the review queue only to people who can approve', async () => {
  const { user } = renderApp('/', 'several')
  await user.click(await screen.findByRole('button', { name: 'Open The Harbour Post' }))
  expect(await screen.findByRole('link', { name: 'Review queue' })).toBeVisible()
  await user.click(screen.getByRole('button', { name: /Switch profile/ }))
  await user.click(screen.getByRole('menuitem', { name: /जनपद समाचार/ }))
  await waitFor(() => expect(screen.queryByRole('link', { name: 'Review queue' })).not.toBeInTheDocument())
})

it('sends writers away from the review address', async () => {
  renderApp('/p/p-hindi/review', 'several')
  expect(await screen.findByRole('heading', { name: 'Dashboard' })).toBeVisible()
})

it('says when the site or the computer is offline', async () => {
  renderApp('/p/p-offline/dashboard', 'several')
  expect(await screen.findByText('Site not answering')).toBeVisible()
  vi.spyOn(navigator, 'onLine', 'get').mockReturnValue(false)
  act(() => void window.dispatchEvent(new Event('offline')))
  expect(screen.getByText('Offline')).toBeVisible()
})

it.each([
  ['p-harbour', 'Account details are up to date'],
  ['p-offline', 'offline-gazette.example is not answering'],
  ['p-valley', 'The site no longer accepts this sign-in. Reconnect to continue.'],
])('reports the result of refreshing %s', async (id, message) => {
  const { user } = renderApp(`/p/${id}/settings`, 'several')
  await user.click(await screen.findByRole('button', { name: 'Refresh details' }))
  expect(await screen.findByText(message)).toBeVisible()
})

it('saves settings, and puts them back when saving fails', async () => {
  const { user, calls } = renderApp('/settings')
  const dark = await screen.findByRole('radio', { name: 'Dark' })
  await user.click(dark)
  expect(document.documentElement.dataset.theme).toBe('dark')
  expect(calls).toContainEqual(expect.objectContaining({ method: 'PATCH', body: { theme: 'dark' } }))
  vi.stubGlobal('fetch', () => Promise.reject(new TypeError()))
  const login = screen.getByRole('switch', { name: 'Start NewsDesk when I log in' })
  await user.click(login)
  expect(await screen.findByText('The setting was not saved')).toBeVisible()
  expect(login).not.toBeChecked()
  expect(dark).toBeChecked()
})

it('deletes a profile only after its address is typed', async () => {
  const { user, calls } = renderApp('/p/p-valley/settings', 'several')
  await user.click(await screen.findByRole('button', { name: 'Delete profile' }))
  const dialog = within(screen.getByRole('dialog', { name: 'Delete Valley Ledger?' }))
  expect(dialog.getByText(/will be lost/)).toBeVisible()
  const confirm = dialog.getByRole('button', { name: 'Delete profile' })
  const field = dialog.getByLabelText('Type valleyledger.example to confirm')
  await user.type(field, 'valley{Enter}')
  expect(confirm).toBeDisabled()
  expect(calls.some((c) => c.method === 'DELETE')).toBe(false)
  await user.type(field, 'ledger.example')
  await user.click(confirm)
  expect(await screen.findByRole('heading', { name: /Where are you working/ })).toBeVisible()
  expect(screen.queryByRole('heading', { name: 'Valley Ledger' })).not.toBeInTheDocument()
  // This profile's password could not be cancelled on the site, so the user is told how.
  expect(screen.getByText(/revoke NewsDesk/)).toBeVisible()
})

it('quits after asking, and shows the closing screen', async () => {
  const { user, calls } = renderApp()
  await user.click(await screen.findByRole('button', { name: 'Quit NewsDesk' }))
  expect(calls.some((c) => c.path === '/api/app/quit')).toBe(false)
  await user.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Quit NewsDesk' }))
  expect(await screen.findByRole('heading', { name: 'NewsDesk has closed' })).toBeVisible()
  expect(screen.getByText(/You can close this tab/)).toBeVisible()
})

it('offers a way back when a screen crashes', () => {
  vi.spyOn(console, 'error').mockImplementation(() => {})
  const Broken = () => {
    throw new Error('broken')
  }
  render(<CrashScreen><Broken /></CrashScreen>)
  expect(screen.getByRole('button', { name: 'Go to profiles' })).toBeVisible()
})
