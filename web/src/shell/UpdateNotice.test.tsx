import { screen, waitFor, within } from '@testing-library/react'
import { expect, it } from 'vitest'
import { renderApp } from '../test/render'

const dashboard = () => screen.findByRole('heading', { level: 1, name: 'Dashboard' }, { timeout: 5000 })
const notice = () => screen.getByRole('status', { name: 'New version of NewsDesk' })

it('says nothing when there is no newer version', async () => {
  const { calls } = renderApp('/p/p-harbour/dashboard', 'several')
  await dashboard()
  await waitFor(() => expect(calls.some((c) => c.path === '/api/updates')).toBe(true))
  expect(notice()).toBeEmptyDOMElement()
  expect(calls.some((c) => c.path === '/api/updates/check')).toBe(false) // a page load never asks GitHub
})

it('shows a newer version with a safe link, and Not now hides it', async () => {
  const { user, calls } = renderApp('/p/p-harbour/dashboard', 'several', ['update'])
  await dashboard()
  await waitFor(() => expect(notice()).toHaveTextContent('A new version of NewsDesk is ready: 1.4.0.'))
  expect(notice()).toHaveTextContent('You have 1.2.0.')
  expect(notice()).toHaveTextContent(/Released [^.]*20\d\d\./)
  const link = within(notice()).getByRole('link', { name: /Download from GitHub/ })
  expect(link).toHaveAttribute('href', 'https://github.com/mevijays/newsdesk/releases/tag/v1.4.0')
  expect(link).toHaveAttribute('target', '_blank')
  expect(link).toHaveAttribute('rel', 'noopener noreferrer')

  await user.click(within(notice()).getByRole('button', { name: 'Not now' }))
  await waitFor(() => expect(notice()).toBeEmptyDOMElement())
  expect(calls).toContainEqual(expect.objectContaining({ method: 'POST', path: '/api/updates/dismiss', body: { version: '1.4.0' } }))
})

it('shows the notice on the first screen too', async () => {
  renderApp('/', 'several', ['update'])
  await screen.findByRole('heading', { level: 1 }, { timeout: 5000 })
  await waitFor(() => expect(notice()).toHaveTextContent('1.4.0'))
})

it('turning the check off in Settings hides the notice and Check now', async () => {
  const { user, calls } = renderApp('/p/p-harbour/settings', 'several', ['update'])
  const toggle = await screen.findByRole('switch', { name: 'Check for new versions of NewsDesk' }, { timeout: 5000 })
  expect(toggle).toBeChecked()
  expect(toggle).toHaveAccessibleDescription(/asks GitHub/)
  await waitFor(() => expect(notice()).toHaveTextContent('1.4.0'))
  await user.click(toggle)
  await waitFor(() => expect(notice()).toBeEmptyDOMElement())
  expect(screen.queryByRole('button', { name: 'Check now' })).not.toBeInTheDocument()
  expect(calls).toContainEqual(expect.objectContaining({ method: 'PATCH', path: '/api/settings', body: { checkUpdates: false } }))
})

it('Check now answers in plain words and is refused again within a minute', async () => {
  const { user } = renderApp('/p/p-harbour/settings', 'several')
  const button = await screen.findByRole('button', { name: 'Check now' }, { timeout: 5000 })
  await user.click(button)
  expect(await screen.findByText('You have the newest version.')).toBeInTheDocument()
  await user.click(button)
  expect(await screen.findByText('NewsDesk checked a moment ago. Try again in a minute.')).toBeInTheDocument()
})

it('Check now offline says it will try again', async () => {
  const { user } = renderApp('/p/p-harbour/settings', 'several', ['offline'])
  await user.click(await screen.findByRole('button', { name: 'Check now' }, { timeout: 5000 }))
  expect(await screen.findByText(/could not check for a new version just now/)).toBeInTheDocument()
})

it('shows nothing about updates in a build without the check', async () => {
  const { calls } = renderApp('/p/p-harbour/settings', 'several', ['noupdates', 'update'])
  await screen.findByRole('heading', { level: 1, name: 'Settings' }, { timeout: 5000 })
  await waitFor(() => expect(calls.some((c) => c.path === '/api/updates')).toBe(true))
  await new Promise((r) => setTimeout(r, 50))
  expect(screen.queryByRole('switch', { name: 'Check for new versions of NewsDesk' })).not.toBeInTheDocument()
  expect(notice()).toBeEmptyDOMElement()
})
