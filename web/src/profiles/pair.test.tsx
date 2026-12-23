import { cleanup, screen, waitFor } from '@testing-library/react'
import { expect, it } from 'vitest'
import { renderApp } from '../test/render'

const code = (host: string, secret = 'c2VjcmV0') => `newsdesk1.${btoa(`https://${host}/`).replace(/=+$/, '')}.${secret}`

async function enter(text: string, button = 'Check site') {
  const app = renderApp('/connect')
  await app.user.type(await screen.findByLabelText('Site address'), text)
  await app.user.click(screen.getByRole('button', { name: button }))
  return app
}

it('connects through the plugin with a code from the site and tests the connection', async () => {
  const { user, calls, tab } = await enter('plugin.example')
  await user.click(await screen.findByRole('button', { name: 'Get a connection code' }))
  expect(tab.location.href).toContain('mode=code')
  expect(tab.opener).toBeNull()

  const field = await screen.findByLabelText('Connection code')
  await user.type(field, 'newsdesk1.abc')
  await user.click(screen.getByRole('button', { name: 'Finish connecting' }))
  expect(field).toHaveAccessibleDescription(/not a complete connection code/)
  expect(calls.some((c) => c.path.endsWith('/pair'))).toBe(false)

  await user.clear(field)
  await user.type(field, code('plugin.example', 'used'))
  await user.click(screen.getByRole('button', { name: 'Finish connecting' }))
  expect(await screen.findByRole('heading', { name: /This connection code does not work/ })).toBeVisible()

  await user.clear(field)
  await user.type(field, code('plugin.example'))
  await user.click(screen.getByRole('button', { name: 'Finish connecting' }))
  expect(await screen.findByRole('heading', { name: 'You are connected' })).toBeVisible()
  expect(await screen.findByText('The connection works.')).toBeVisible()
  expect(calls).toContainEqual(
    expect.objectContaining({ path: '/api/profiles/pair', body: expect.objectContaining({ url: 'https://plugin.example' }) }),
  )
})

it('says which part a firewall blocks', async () => {
  const { user } = await enter(code('plugin-nopictures.example'), 'Connect')
  expect(await screen.findByText(/something on the site’s side blocks part of it/)).toBeVisible()
  expect(screen.getByRole('heading', { name: /A firewall is blocking NewsDesk/ })).toBeVisible()
  await user.click(screen.getByRole('button', { name: 'Test again' }))
  expect(await screen.findByRole('button', { name: 'Test again' })).toBeVisible()
})

it('takes a code in place of the address, and explains one that does not work', async () => {
  const { user, calls } = await enter(code('plugin.example', 'used'), 'Connect')
  expect(await screen.findByRole('heading', { name: /This connection code does not work/ })).toBeVisible()
  await user.clear(screen.getByLabelText('Site address'))
  await user.type(screen.getByLabelText('Site address'), code('plugin.example'))
  await user.click(screen.getByRole('button', { name: 'Connect' }))
  expect(await screen.findByRole('heading', { name: 'You are connected' })).toBeVisible()
  expect(calls.some((c) => c.path.endsWith('/check'))).toBe(false)
})

it('still offers the way without the plugin, unless the site blocks it', async () => {
  const { user, calls } = await enter('plugin.example')
  await user.click(await screen.findByRole('button', { name: 'Connect without the plugin' }))
  await waitFor(() => expect(calls.some((c) => c.path === '/api/profiles/connect')).toBe(true))
  cleanup()
  await enter('pluginonly.example')
  expect(await screen.findByRole('button', { name: 'Get a connection code' })).toBeVisible()
  expect(screen.queryByRole('button', { name: 'Connect without the plugin' })).not.toBeInTheDocument()
})

it.each([
  ['nowayin.example', true],
  ['blocked.example', true],
  ['offline.example', false],
])('suggests the plugin where it helps: %s', async (host, helps) => {
  await enter(host)
  await screen.findByRole('button', { name: 'Check again' })
  expect(!!screen.queryByRole('button', { name: 'Save the plugin file' })).toBe(helps)
})

it('refuses a code of another site when reconnecting', async () => {
  const { user, calls } = renderApp('/connect')
  await user.type(await screen.findByLabelText('Site address'), code('plugin.example'))
  await user.click(screen.getByRole('button', { name: 'Connect' }))
  await screen.findByRole('heading', { name: 'You are connected' })
  await user.click(screen.getByRole('button', { name: 'Open profile' }))
  await user.click((await screen.findAllByRole('link', { name: /Settings/ }))[0]!)
  expect(await screen.findByText('Connected through the NewsDesk plugin on the site.')).toBeVisible()
  await user.click(screen.getByRole('button', { name: 'Test site connection' }))
  expect(await screen.findByText('The connection works.')).toBeVisible()
  await user.click(screen.getByRole('link', { name: 'Reconnect' }))
  await user.click(await screen.findByRole('button', { name: 'Get a connection code' }))
  await user.type(await screen.findByLabelText('Connection code'), code('other-plugin.example'))
  await user.click(screen.getByRole('button', { name: 'Finish connecting' }))
  expect(await screen.findByRole('heading', { name: /This code is for a different site/ })).toBeVisible()
  expect(calls.at(-1)).toMatchObject({ path: '/api/profiles/pair', body: { profileId: expect.any(String) } })
})
