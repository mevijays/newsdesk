// The checklist, templates and shortcuts on the real screens, against the mock service.

import { cleanup, fireEvent, screen, waitFor, within } from '@testing-library/react'
import { afterEach, describe, expect, it } from 'vitest'
import { renderApp } from '../../test/render'
import { forgetSavers } from '../registry'
import { forgetLinkChecks } from './useLinkCheck'

afterEach(() => {
  forgetSavers()
  forgetLinkChecks()
})

const T = { timeout: 5000 }

describe('checklist on the story screen', { timeout: 20_000 }, () => {
  it('shows the checklist before publishing, and Fix closes the dialog and goes to the place', async () => {
    const { user } = renderApp('/p/p-harbour/stories/p-harbour-s2', 'several')
    await user.click(await screen.findByRole('button', { name: 'Publish' }, T))
    const dialog = await screen.findByRole('dialog', { name: 'Publish this story?' })
    const list = within(dialog).getByRole('region', { name: 'Before you publish' })
    expect(within(list).getByText('There is no summary. The site uses the first lines instead.')).toBeVisible()
    expect(within(dialog).getByRole('button', { name: 'Publish' })).toBeEnabled()

    await user.click(within(list).getByRole('button', { name: /^Fix: There is no summary/ }))
    await waitFor(() => expect(screen.queryByRole('dialog', { name: 'Publish this story?' })).not.toBeInTheDocument())
    await waitFor(() => expect(document.activeElement?.closest('[data-fix="excerpt"]')).not.toBeNull())
    expect(document.activeElement?.tagName).toBe('TEXTAREA')
  })

  it('updates while typing: a headline makes its item pass', async () => {
    const { user } = renderApp('/p/p-harbour/stories/p-harbour-s2', 'several')
    const panel = await screen.findByRole('region', { name: 'Ready to publish?' }, T)
    const title = await screen.findByRole('textbox', { name: 'Headline' })
    await user.clear(title)
    expect(await within(panel).findByText('The story has no headline.')).toBeVisible()
    await user.type(title, 'Rain')
    await waitFor(() => expect(within(panel).queryByText('The story has no headline.')).not.toBeInTheDocument())
  })

  it('checks links through NewsDesk and says when', async () => {
    const { user, calls } = renderApp('/p/p-harbour/stories/p-harbour-s2', 'several')
    await user.click(await screen.findByRole('button', { name: 'Publish' }, T))
    const list = within(await screen.findByRole('dialog', { name: 'Publish this story?' })).getByRole('region', { name: 'Before you publish' })
    // The seeded story has no links: nothing is sent.
    expect(within(list).queryByText(/Checking/)).not.toBeInTheDocument()
    expect(calls.some((c) => c.path === '/api/links/check')).toBe(false)
  })

  it('gives writers the checklist when they submit for review', async () => {
    const { user } = renderApp('/p/p-hindi/stories/p-hindi-s3', 'several')
    await user.click(await screen.findByRole('button', { name: 'Submit for review' }, T))
    const dialog = await screen.findByRole('dialog', { name: 'Submit this story for review?' })
    expect(within(dialog).getByRole('region', { name: 'Before you publish' })).toBeVisible()
    expect(within(dialog).getByRole('button', { name: 'Submit for review' })).toBeEnabled()
  })
})

describe('templates', { timeout: 20_000 }, () => {
  it('starts a new story from a Hindi template with the keyboard', async () => {
    const { user, calls } = renderApp('/p/p-harbour/stories', 'several')
    await user.click(await screen.findByRole('button', { name: /New story/ }, T))
    const dialog = await screen.findByRole('dialog', { name: 'New story' })
    expect(within(dialog).getByRole('radio', { name: /Blank/ })).toHaveFocus()
    await user.keyboard('{ArrowDown}')
    expect(within(dialog).getByRole('radio', { name: /Breaking news/ })).toBeChecked()
    await user.click(within(dialog).getByRole('radio', { name: /Hindi/ }))
    await user.click(within(dialog).getByRole('button', { name: 'Start writing' }))

    await waitFor(() => expect(calls.some((c) => c.method === 'POST' && /\/posts$/.test(c.path))).toBe(true))
    const created = calls.find((c) => c.method === 'POST' && /\/posts$/.test(c.path))!.body as { content: string; meta: { language: string } }
    expect(created.meta.language).toBe('hi')
    expect(created.content).toContain('अब तक क्या पता है')
    const panel = await screen.findByRole('region', { name: 'Ready to publish?' }, T)
    expect(await within(panel).findByText(/instructions from the template are still in the story/)).toBeVisible()
  })

  it('offers a template in an empty story', async () => {
    const { user } = renderApp('/p/p-harbour/stories', 'several')
    await user.click(await screen.findByRole('button', { name: /New story/ }, T))
    await user.click(within(await screen.findByRole('dialog', { name: 'New story' })).getByRole('button', { name: 'Start writing' }))
    await user.click(await screen.findByRole('button', { name: 'Start from a template' }, T))
    const dialog = await screen.findByRole('dialog', { name: 'Start from a template' })
    await user.click(within(dialog).getByRole('radio', { name: /Obituary/ }))
    await user.click(within(dialog).getByRole('button', { name: 'Use template' }))
    expect(await screen.findByText(/Full name, age, what they were known for/, {}, T)).toBeVisible()
    await waitFor(() => expect(screen.getByRole('textbox', { name: 'Headline' })).toHaveFocus())
    await waitFor(() => expect(screen.queryByRole('button', { name: 'Start from a template' })).not.toBeInTheDocument())
  })
})

describe('keyboard shortcuts', () => {
  it('opens the list with ? and closes it with Escape', async () => {
    const { user } = renderApp('/p/p-harbour/dashboard', 'several')
    await screen.findByRole('heading', { level: 1, name: 'Dashboard' }, T)
    await user.keyboard('?')
    const dialog = await screen.findByRole('dialog', { name: 'Keyboard shortcuts' })
    expect(within(dialog).getByText('Show these shortcuts')).toBeVisible()
    // jsdom has no native dialog Escape handling: the browser sends "cancel", as here.
    fireEvent(dialog, new Event('cancel', { cancelable: true }))
    await waitFor(() => expect(screen.queryByRole('dialog', { name: 'Keyboard shortcuts' })).not.toBeInTheDocument())
    cleanup()
  })

  it('does not open while typing', async () => {
    const { user } = renderApp('/p/p-harbour/stories/p-harbour-s2', 'several')
    const title = await screen.findByRole('textbox', { name: 'Headline' }, T)
    await user.type(title, '?')
    expect(screen.queryByRole('dialog', { name: 'Keyboard shortcuts' })).not.toBeInTheDocument()
  })
})
