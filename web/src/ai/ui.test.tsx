import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { createMockFetch } from '../api/mock/server'
import { App } from '../App'
import { forgetSavers } from '../stories/registry'
import { renderApp } from '../test/render'

afterEach(() => forgetSavers())

// jsdom has no layout; the editor asks for it when it scrolls to a change.
const noRects = () => Object.assign([], { item: () => null }) as unknown as DOMRectList
Range.prototype.getClientRects ??= noRects
Range.prototype.getBoundingClientRect ??= () => new DOMRect()
Element.prototype.scrollIntoView ??= () => {}

/** The whole app with AI already set up in the mock service. */
async function renderWithAI(path: string) {
  const mock = createMockFetch({
    scenario: 'several',
    latency: 0,
    approveAfter: 0,
  })
  await mock('/api/settings', {
    method: 'PATCH',
    headers: { 'X-NewsDesk': '1' },
    body: JSON.stringify({ aiBaseUrl: 'http://localhost:11434/v1', aiModel: 'llama3.2:3b' }),
  })
  const calls: { method: string; path: string; body: unknown }[] = []
  vi.stubGlobal('fetch', (input: string, init?: RequestInit) => {
    calls.push({
      method: init?.method ?? 'GET',
      path: input,
      body: init?.body && JSON.parse(String(init.body)),
    })
    return mock(input, init)
  })
  render(
    <MemoryRouter initialEntries={[path]}>
      <App />
    </MemoryRouter>,
  )
  return { user: userEvent.setup(), calls }
}

describe('AI settings', { timeout: 60_000 }, () => {
  it('checks the address, tests the connection, saves it with a key, and removes the key', async () => {
    const { user, calls } = renderApp('/settings')
    const address = await screen.findByRole('textbox', { name: 'Address' }, { timeout: 10_000 })
    expect(screen.getByText(/Story text is sent to this address only when you press an AI button/)).toBeVisible()
    expect(screen.getByText(/Local models such as Ollama need no key/)).toBeVisible()

    await user.type(address, 'http://ai.example.com/v1')
    await user.tab()
    expect(await screen.findByText(/Plain http is only allowed for this computer/)).toBeVisible()
    await user.click(screen.getByRole('button', { name: 'Save' }))
    expect(calls.some((c) => c.path === '/api/settings' && c.method === 'PATCH')).toBe(false)

    await user.clear(address)
    await user.type(address, 'http://localhost:11434/v1')
    await user.click(screen.getByRole('button', { name: 'Test connection' }))
    expect(await screen.findByText(/It works/, {}, { timeout: 10_000 })).toBeVisible()
    expect(screen.getByRole('combobox', { name: 'Model' })).toHaveValue('llama3.2:3b')
    expect(calls.find((c) => c.path === '/api/ai/test')!.body).toEqual({ baseUrl: 'http://localhost:11434/v1', model: '' })

    const key = screen.getByLabelText('Key')
    await user.type(key, 'sk-test-123')
    await user.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(calls.some((c) => c.path === '/api/settings/ai-key' && c.method === 'PUT')).toBe(true))
    expect(await screen.findByText(/A key is stored on this computer/)).toBeVisible()
    expect(key).toHaveValue('')
    const patch = calls.find((c) => c.path === '/api/settings' && c.method === 'PATCH')!
    expect(patch.body).toEqual({ aiBaseUrl: 'http://localhost:11434/v1', aiModel: 'llama3.2:3b' })
    expect(calls.indexOf(patch)).toBeLessThan(calls.findIndex((c) => c.path === '/api/settings/ai-key'))

    await user.click(screen.getByRole('button', { name: 'Remove key' }))
    expect(await screen.findByText(/No key is stored/)).toBeVisible()
    expect(await screen.findByText(/1 connection tests/)).toBeVisible()
  })

  it('explains a failed test', async () => {
    const { user } = renderApp('/settings')
    await user.type(await screen.findByRole('textbox', { name: 'Address' }, { timeout: 10_000 }), 'http://localhost:9/offline')
    await user.click(screen.getByRole('button', { name: 'Test connection' }))
    expect(await screen.findByText('The AI service cannot be reached', {}, { timeout: 10_000 })).toBeVisible()
  })
})

describe('AI in the story screen', { timeout: 60_000 }, () => {
  it('is hidden until an endpoint is set', async () => {
    renderApp('/p/p-harbour/stories/p-harbour-s2', 'several')
    await screen.findByRole('textbox', { name: 'Headline' }, { timeout: 10_000 })
    expect(screen.queryByRole('button', { name: 'AI' })).toBeNull()
  })

  it('suggests, applies a headline fix only when accepted, and keeps the text before it in the history', async () => {
    const { user, calls } = await renderWithAI('/p/p-harbour/stories/p-harbour-s2')
    const headline = await screen.findByRole('textbox', { name: 'Headline' }, { timeout: 10_000 })
    await user.clear(headline)
    await user.type(headline, 'Goverment shuts schools')
    await user.click(screen.getByRole('button', { name: 'AI' }))
    await user.click(screen.getByRole('menuitem', { name: 'Check spelling and grammar' }))
    const panel = await screen.findByRole('complementary', { name: 'AI suggestions' })
    const card = await within(panel).findByRole('listitem', { name: /replace Goverment with Government/ }, { timeout: 10_000 })
    expect(headline).toHaveValue('Goverment shuts schools') // nothing changes on its own

    card.focus()
    await user.keyboard('a')
    await waitFor(() => expect(headline).toHaveValue('Government shuts schools'))
    expect(within(card).getByText('Accepted')).toBeVisible()
    const review = calls.find((c) => c.path === '/api/ai/review')!.body as { title: string; language: string }
    expect(review).toMatchObject({ title: 'Goverment shuts schools' })
    expect(calls.some((c) => c.method === 'PATCH' && (c.body as { reason?: string }).reason === 'before_ai')).toBe(true)

    // The language choice is kept with the story.
    await user.selectOptions(within(panel).getByRole('combobox', { name: 'Story language' }), 'hinglish')
    expect(within(panel).getByRole('button', { name: 'Check again in Hinglish' })).toBeVisible()
    await user.click(within(panel).getByRole('button', { name: 'Close suggestions' }))
  })

  it('streams a rewrite, compares it, and replaces the story text only on Accept', async () => {
    const { user } = await renderWithAI('/p/p-harbour/stories/p-harbour-s2')
    await screen.findByRole('textbox', { name: 'Headline' }, { timeout: 10_000 })
    const story = screen.getByRole('textbox', { name: 'Story text' })
    const before = story.textContent
    await user.click(screen.getByRole('button', { name: 'AI' }))
    await user.click(screen.getByRole('menuitem', { name: 'Make shorter' }))
    const dialog = await screen.findByRole('dialog', { name: /Shorter version/ })
    expect(within(dialog).getByText(/Being written/)).toBeVisible()
    const accept = await within(dialog).findByRole('button', { name: 'Replace the story text' }, { timeout: 10_000 })
    expect(within(dialog).getByText('Original')).toBeVisible()
    expect(story.textContent).toBe(before)
    await user.click(accept)
    await waitFor(() => expect(screen.queryByRole('dialog', { name: /Shorter version/ })).toBeNull())
    expect(story.textContent).not.toBe(before)
    expect(await screen.findByText('The new text is in the story')).toBeVisible()
  })

  it('offers headline ideas one at a time, with undo', async () => {
    const { user } = await renderWithAI('/p/p-harbour/stories/p-harbour-s2')
    const headline = await screen.findByRole('textbox', { name: 'Headline' }, { timeout: 10_000 })
    const original = (headline as HTMLTextAreaElement).value
    await user.click(screen.getByRole('button', { name: 'AI' }))
    await user.click(screen.getByRole('menuitem', { name: 'Suggest headlines' }))
    const dialog = await screen.findByRole('dialog', { name: /Headline ideas/ })
    const use = await within(dialog).findAllByRole('button', { name: 'Use as headline' }, { timeout: 10_000 })
    expect(use.length).toBeGreaterThanOrEqual(4)
    await user.click(use[1]!)
    await waitFor(() => expect(headline).not.toHaveValue(original))
    await user.click(within(dialog).getByRole('button', { name: /Undo/ }))
    await waitFor(() => expect(headline).toHaveValue(original))
  })
})
