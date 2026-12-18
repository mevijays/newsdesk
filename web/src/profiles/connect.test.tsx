import { screen, waitFor, within } from '@testing-library/react'
import { expect, it } from 'vitest'
import { renderApp } from '../test/render'

const slow = { timeout: 3000 }

async function checkSite(address: string, scenario: 'empty' | 'several' = 'empty') {
  const app = renderApp('/', scenario)
  await app.user.click(await screen.findByRole('link', { name: 'Create profile' }))
  await app.user.type(screen.getByLabelText('Site address'), address)
  await app.user.click(screen.getByRole('button', { name: 'Check site' }))
  return app
}

it('asks for an address before checking', async () => {
  const { user, calls } = renderApp('/connect')
  await user.click(await screen.findByRole('button', { name: 'Check site' }))
  expect(screen.getByLabelText('Site address')).toHaveAccessibleDescription(/Enter the address/)
  expect(calls.some((c) => c.path.endsWith('/check'))).toBe(false)
})

it('connects in auto mode, names the profile and opens it', async () => {
  const { user, calls, tab, open } = await checkSite('daily.example')
  await user.click(await screen.findByRole('button', { name: 'Connect' }))
  expect(open).toHaveBeenCalledOnce()
  expect(await screen.findByText('Waiting for your approval')).toBeVisible()
  expect(tab.location.href).toContain('/mock-site')
  expect(tab.opener).toBeNull()

  expect(await screen.findByRole('heading', { name: 'You are connected' }, slow)).toBeVisible()
  expect(screen.getByText('Asha Menon')).toBeVisible()
  expect(screen.getByText('Publish and schedule your stories')).toBeVisible()

  const name = screen.getByLabelText('Profile name')
  expect(name).toHaveValue('The Daily Example')
  await user.clear(name)
  await user.type(name, 'Morning desk')
  await user.click(screen.getByRole('radio', { name: 'Plum' }))
  await user.click(screen.getByRole('button', { name: 'Open profile' }))
  expect(await screen.findByRole('heading', { name: 'Dashboard' })).toBeVisible()
  expect(calls).toContainEqual(
    expect.objectContaining({ method: 'PATCH', body: { label: 'Morning desk', color: '#7a3b74' } }),
  )
})

it('opens the tab before any network call finishes', async () => {
  const { user, calls, open } = await checkSite('daily.example')
  const button = await screen.findByRole('button', { name: 'Connect' })
  let startedBefore = true
  open.mockImplementation(() => {
    startedBefore = calls.some((c) => c.path === '/api/profiles/connect')
    return null
  })
  await user.click(button)
  expect(startedBefore).toBe(false)
  // A blocked tab leaves a link to use instead.
  expect(await screen.findByText(/blocked the new tab/)).toBeVisible()
  expect(screen.getByRole('link', { name: /Open the approval page/ })).toHaveAttribute('target', '_blank')
})

it('takes a pasted password in manual mode and refuses an ordinary one', async () => {
  const { user, calls } = await checkSite('manual.example')
  await user.click(await screen.findByRole('button', { name: 'Connect' }))
  const name = await screen.findByLabelText('Username')
  const password = screen.getByLabelText('Password made for NewsDesk')
  const finish = screen.getByRole('button', { name: 'Finish connecting' })
  expect(screen.getAllByRole('listitem').length).toBeGreaterThanOrEqual(4)

  await user.type(name, 'wrong')
  await user.type(password, 'my real password')
  await user.click(finish)
  expect(password).toHaveAccessibleDescription(/Do not use your normal password/)
  expect(calls.some((c) => c.path.endsWith('/manual'))).toBe(false)

  await user.clear(password)
  await user.type(password, 'abcd EFGH 1234 ijkl MNOP 5678')
  await user.click(finish)
  expect(await screen.findByText('The site did not accept this username and password')).toBeVisible()

  await user.clear(name)
  await user.type(name, 'asha')
  await user.click(finish)
  expect(await screen.findByRole('heading', { name: 'You are connected' })).toBeVisible()
})

it('falls back to pasting when the site blocks the return to NewsDesk', async () => {
  const { user, tab } = await checkSite('firewall.example')
  await user.click(await screen.findByRole('button', { name: 'Connect' }))
  expect(await screen.findByText(/security settings do not let the approval page return/)).toBeVisible()
  expect(screen.getByRole('heading', { name: 'Approve NewsDesk, then paste the password' })).toBeVisible()
  expect(tab.location.href).toContain('mode=manual')
  await user.type(screen.getByLabelText('Username'), 'asha')
  await user.type(screen.getByLabelText('Password made for NewsDesk'), 'abcd EFGH 1234 ijkl MNOP 5678')
  await user.click(screen.getByRole('button', { name: 'Finish connecting' }))
  expect(await screen.findByRole('heading', { name: 'You are connected' })).toBeVisible()
})

it('offers the approval page without the return when the site shows an error', async () => {
  const { user } = await checkSite('waiting.example')
  await user.click(await screen.findByRole('button', { name: 'Connect' }))
  expect(screen.queryByText(/security settings do not let/)).not.toBeInTheDocument()
  await user.click(await screen.findByText('Did your site show an error or a password instead?'))
  const plain = screen.getByRole('link', { name: /without the return/ })
  expect(plain).toHaveAttribute('href', expect.stringContaining('mode=manual'))
  expect(plain).toHaveAttribute('target', '_blank')
  expect(screen.getByRole('link', { name: /Open the approval page/ })).toHaveAttribute('href', expect.stringContaining('mode=auto'))
})

it('explains a blocking issue and offers no way past it', async () => {
  await checkSite('blocked.example')
  expect(await screen.findByRole('heading', { name: /does not let apps connect/ })).toBeVisible()
  expect(screen.getByText('How to fix it')).toBeVisible()
  expect(screen.queryByRole('button', { name: 'Connect' })).not.toBeInTheDocument()
  expect(screen.getByRole('button', { name: 'Check again' })).toBeVisible()
})

it('shows warnings but lets the user connect', async () => {
  await checkSite('warning.example')
  expect(await screen.findByRole('heading', { name: /old version of WordPress/ })).toBeVisible()
  expect(screen.getByRole('button', { name: 'Connect' })).toBeVisible()
})

it.each([
  ['rejected', 'The connection was not approved'],
  ['expired', 'The request ran out of time'],
  ['failed', 'The connection did not work'],
])('lets the user try again after %s', async (word, title) => {
  const { user } = await checkSite(`${word}.example`)
  await user.click(await screen.findByRole('button', { name: 'Connect' }))
  expect(await screen.findByRole('heading', { name: title }, slow)).toBeVisible()
  await user.click(screen.getByRole('button', { name: 'Try again' }))
  expect(await screen.findByRole('button', { name: 'Connect' })).toBeVisible()
})

it('reconnects an existing profile without asking for its address', async () => {
  const { user, calls } = renderApp('/', 'several')
  const card = (await screen.findByRole('heading', { name: 'Valley Ledger' })).closest('li')!
  expect(within(card).getByText('Signed out')).toBeVisible()
  await user.click(within(card).getByRole('link', { name: 'Reconnect Valley Ledger' }))
  await user.click(await screen.findByRole('button', { name: 'Connect' }))
  expect(await screen.findByRole('heading', { name: 'You are connected again' }, slow)).toBeVisible()
  expect(screen.queryByLabelText('Profile name')).not.toBeInTheDocument()
  await waitFor(() =>
    expect(calls).toContainEqual(
      expect.objectContaining({ body: { url: 'https://valleyledger.example', profileId: 'p-valley' } }),
    ),
  )
})
