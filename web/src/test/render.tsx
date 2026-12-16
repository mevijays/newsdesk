import { render } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router'
import { vi } from 'vitest'
import { createMockFetch, type Flag, type Scenario } from '../api/mock/server'
import { App } from '../App'

/** Renders the whole app at a path against the mock service. Every call is recorded in `calls`. */
export function renderApp(path = '/', scenario: Scenario = 'empty', flags: Flag[] = []) {
  const mock = createMockFetch({ scenario, latency: 0, approveAfter: 0, flags })
  const calls: { method: string; path: string; body: unknown }[] = []
  vi.stubGlobal('fetch', (input: string, init?: RequestInit) => {
    calls.push({ method: init?.method ?? 'GET', path: input, body: init?.body && JSON.parse(String(init.body)) })
    return mock(input, init)
  })
  const tab = { location: { href: '' }, opener: {} as unknown, close: vi.fn() }
  const open = vi.fn<() => typeof tab | null>(() => tab)
  vi.stubGlobal('open', open)
  render(
    <MemoryRouter initialEntries={[path]}>
      <App />
    </MemoryRouter>,
  )
  return { user: userEvent.setup(), calls, tab, open }
}
