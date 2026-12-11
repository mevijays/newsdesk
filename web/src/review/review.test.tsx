import { render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, describe, expect, it } from 'vitest'
import { profile } from '../api/mock/data'
import type { Post, ReviewNote } from '../api/types'
import { forgetSavers } from '../stories/registry'
import { renderApp } from '../test/render'
import { NoteThread } from './NoteThread'

afterEach(() => forgetSavers())

const reviews = (calls: { method: string; path: string; body: unknown }[], id: string) =>
  calls.filter((c) => c.method === 'POST' && c.path === `/api/posts/${id}/review`)

// These render the whole app with real timers, which takes seconds on a busy machine.
describe('review', { timeout: 20_000 }, () => {
  it('lists the stories waiting, oldest first, with a count in the sidebar', async () => {
    renderApp('/p/p-harbour/review', 'several')
    await screen.findByText(/4 stories wait for review/, {}, { timeout: 4000 })
    const list = within(screen.getByRole('main')).getAllByRole('listitem')
    const titles = list.map((li) => within(li).getAllByRole('link')[0]!.textContent)
    expect(titles).toContain('Metro ka naya route: Ring Road par 6 naye station, kaam March se')
    expect(titles.indexOf('Metro ka naya route: Ring Road par 6 naye station, kaam March se')).toBeLessThan(titles.indexOf('Night buses return to the old town from Monday'))
    expect(screen.getByText(/4 stories wait for review/)).toBeVisible()
    expect(await screen.findByRole('link', { name: /Review queue\s*4\s*waiting for review/ })).toBeVisible()
    expect(await within(list.find((li) => li.textContent?.includes('Night buses'))!).findByText('2 notes')).toBeVisible()
  })

  it('shows what changed since the return, and returns with a note', async () => {
    const { user, calls } = renderApp('/p/p-harbour/stories/p-harbour-r3', 'several')
    expect(await screen.findByRole('heading', { name: /Waiting for your review/ }, { timeout: 4000 })).toBeVisible()
    // The version returned to the writer is the one to compare with.
    const select = await screen.findByRole('combobox', { name: 'Compare with' })
    expect((select as HTMLSelectElement).selectedOptions[0]!.textContent).toMatch(/by you/)
    expect(screen.getByText('Please add the timetable and a quote from the transport office.')).toBeVisible()

    await user.click(screen.getAllByRole('button', { name: 'Return with note…' })[0]!)
    const dialog = await screen.findByRole('dialog', { name: 'Return to the writer' })
    const send = within(dialog).getByRole('button', { name: 'Return with note' })
    expect(send).toBeDisabled()
    await user.type(within(dialog).getByRole('textbox', { name: 'What should change?' }), 'Kavita Rao ka pura pad likhiye.')
    await user.click(send)
    await waitFor(() => expect(reviews(calls, 'p-harbour-r3')).toHaveLength(1))
    expect(reviews(calls, 'p-harbour-r3')[0]!.body).toMatchObject({ approve: false, note: 'Kavita Rao ka pura pad likhiye.' })
    expect(await screen.findByText('Returned to Priya Nair')).toBeVisible()
    expect(await screen.findByText(/You returned this story to/)).toBeVisible()
  })

  it('approves and publishes from the top bar', async () => {
    const { user, calls } = renderApp('/p/p-harbour/stories/p-harbour-r2', 'several')
    await screen.findByRole('heading', { name: /Waiting for your review/ }, { timeout: 4000 })
    // In the top bar, and in the review bar.
    expect(screen.getAllByRole('button', { name: 'Approve and publish' })).toHaveLength(2)
    await user.click(screen.getAllByRole('button', { name: 'Approve and publish' })[0]!)
    const dialog = await screen.findByRole('dialog', { name: 'Approve and publish?' })
    await user.click(within(dialog).getByRole('button', { name: 'Approve and publish' }))
    await waitFor(() => expect(reviews(calls, 'p-harbour-r2')).toHaveLength(1))
    expect(reviews(calls, 'p-harbour-r2')[0]!.body).toMatchObject({ approve: true, status: 'publish', note: '' })
    expect(await screen.findByText('Approved')).toBeVisible()
  })

  it('shows writers what they sent and what came back', async () => {
    const { user } = renderApp('/p/p-hindi/dashboard', 'several')
    await user.click(await screen.findByRole('link', { name: 'Sent for review' }, { timeout: 4000 }))
    expect(await screen.findByRole('heading', { name: 'Sent for review' })).toBeVisible()
    const returned = await screen.findByRole('link', { name: 'Board exam ki date sheet jaari, 18 February se shuru honge paper' })
    expect(screen.getByText(/Date sheet ki PDF ka link/)).toBeVisible()
    expect(screen.getByText('किसानों को अब सात दिन में मिलेगा गन्ने का भुगतान')).toBeVisible()
    await user.click(returned)
    expect(await screen.findByText(/Returned by/, {}, { timeout: 4000 })).toBeVisible()
    expect(screen.getByRole('button', { name: 'Submit again for review' })).toBeVisible()
    expect(screen.queryByRole('heading', { name: /Waiting for your review/ })).not.toBeInTheDocument()
  })
})

it('says plainly when notes cannot reach the writer', () => {
  const post = { id: 'x', wpId: 4 } as Post
  const notes: ReviewNote[] = [{ id: 1, postId: 'x', remoteId: 0, authorId: 7, authorName: 'Asha', kind: 'note', body: 'ठीक है', createdAt: new Date().toISOString() }]
  render(<NoteThread post={post} profile={profile('p', 'site.example')} notes={notes} reader="Rahul" onAdded={() => {}} />)
  expect(screen.getByText(/Rahul will not see them unless the NewsDesk plugin is added to the site/)).toBeVisible()
  expect(screen.getByText('Only on this computer')).toBeVisible()
  expect(screen.getByText('ठीक है')).toHaveAttribute('dir', 'auto')
})
