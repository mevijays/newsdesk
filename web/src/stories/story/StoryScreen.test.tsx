import { cleanup, screen, waitFor, within } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderApp } from '../../test/render'
import { forgetSavers } from '../registry'
import { listRescues } from '../rescue'

afterEach(() => forgetSavers())

const headlineField = () => screen.findByRole('textbox', { name: 'Headline' }, { timeout: 4000 })
const patches = (calls: { method: string; path: string; body: unknown }[], id: string) =>
  calls.filter((c) => c.method === 'PATCH' && c.path.startsWith(`/api/posts/${id}`))

// These render the whole app with real timers, which takes seconds on a busy machine.
describe('story screen', { timeout: 15_000 }, () => {
  it('saves what is typed in the headline, about a second after typing stops', async () => {
    const { user, calls } = renderApp('/p/p-harbour/stories/p-harbour-s2', 'several')
    const title = await headlineField()
    await user.type(title, ' today')
    expect(patches(calls, 'p-harbour-s2')).toHaveLength(0)
    await waitFor(() => expect(patches(calls, 'p-harbour-s2')).toHaveLength(1), { timeout: 3000 })
    expect(patches(calls, 'p-harbour-s2')[0]!.body).toMatchObject({ title: 'Monsoon arrives early: schools shut in four districts today', reason: 'autosave' })
    expect(await screen.findByText(/Saved/)).toBeVisible()
  })

  it('keeps the text when NewsDesk stops answering, says so, and offers it on the next visit', async () => {
    const { user } = renderApp('/p/p-harbour/stories/p-harbour-s2', 'several')
    const title = await headlineField()
    vi.stubGlobal('fetch', async () => {
      throw new TypeError('Failed to fetch')
    })
    await user.type(title, ' — kept')
    expect(await screen.findByText(/Not saved: NewsDesk is not answering/, {}, { timeout: 3000 })).toBeVisible()
    expect(screen.getByText(/Your text is kept in this browser/)).toBeVisible()
    expect(listRescues({ postId: 'p-harbour-s2' })[0]?.fields.title).toMatch(/— kept$/)

    // A later visit, with the service back but without the text. The page with the old screen is gone.
    forgetSavers()
    cleanup()
    renderApp('/p/p-harbour/stories/p-harbour-s2', 'several')
    expect(await screen.findByText(/could not be saved then/, {}, { timeout: 4000 })).toBeVisible()
    expect(screen.getByRole('button', { name: 'Use the kept text' })).toBeVisible()
  }, 20_000)

  it('shows what can be done about a missed schedule', async () => {
    renderApp('/p/p-harbour/stories/p-harbour-s8', 'several')
    expect(await screen.findByText('The publishing time passed while the story was waiting', {}, { timeout: 4000 })).toBeVisible()
    expect(screen.getByRole('button', { name: 'Publish now' })).toBeVisible()
    expect(screen.getByRole('button', { name: 'Choose a new time' })).toBeVisible()
  })

  it('offers writers review instead of publishing, and editors publishing', async () => {
    renderApp('/p/p-hindi/stories/p-hindi-s3', 'several')
    expect(await screen.findByRole('button', { name: 'Submit for review' }, { timeout: 4000 })).toBeVisible()
    expect(screen.queryByRole('button', { name: 'Publish' })).not.toBeInTheDocument()
    cleanup()
    forgetSavers()
    renderApp('/p/p-harbour/stories/p-harbour-s2', 'several')
    expect(await screen.findByRole('button', { name: 'Publish' }, { timeout: 4000 })).toBeVisible()
  })

  it('asks before publishing and warns without blocking', async () => {
    const { user } = renderApp('/p/p-harbour/stories/p-harbour-s2', 'several')
    await user.click(await screen.findByRole('button', { name: 'Publish' }, { timeout: 4000 }))
    const dialog = await screen.findByRole('dialog', { name: 'Publish this story?' })
    expect(within(dialog).getByText('There is no featured image.')).toBeVisible()
    expect(within(dialog).getByRole('button', { name: 'Publish' })).toBeEnabled()
  })
})

describe('stories list', () => {
  it('shows tabs with counts and the stories', async () => {
    renderApp('/p/p-harbour/stories', 'several')
    expect(await screen.findByRole('link', { name: /Drafts\s*4/ }, { timeout: 4000 })).toBeVisible()
    expect(await screen.findByRole('link', { name: 'Harbour bridge to close for three nights of repairs' })).toBeVisible()
  })
})
