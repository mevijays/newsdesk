// Accessibility checks with axe on the main screens, against the mock service, in both themes.
// jsdom draws nothing, so axe cannot measure colour contrast here: src/ui/contrast.test.ts checks
// every text colour pair of both themes instead, and the screens were checked in a browser.

import { screen, waitFor, within } from '@testing-library/react'
import axe from 'axe-core'
import { afterEach, describe, expect, it } from 'vitest'
import { forgetLinkChecks } from '../stories/checklist/useLinkCheck'
import { forgetSavers } from '../stories/registry'
import { renderApp } from './render'

afterEach(() => {
  forgetSavers()
  forgetLinkChecks()
})

async function violations(root: Element = document.body) {
  const result = await axe.run(root, {
    rules: {
      'color-contrast': { enabled: false }, // needs real rendering, see above
      'color-contrast-enhanced': { enabled: false },
    },
    resultTypes: ['violations'],
  })
  return result.violations.map((v) => `${v.id}: ${v.help}\n  ${v.nodes.map((n) => n.target.join(' ')).join('\n  ')}`)
}

const ready = (name: string | RegExp) => screen.findByRole('heading', { level: 1, name }, { timeout: 5000 })

const screens: [string, string, () => Promise<unknown>][] = [
  ['profiles', '/', () => ready('Where are you working today?')],
  ['dashboard', '/p/p-harbour/dashboard', () => ready('Dashboard')],
  ['story list', '/p/p-harbour/stories', () => screen.findByRole('link', { name: /Drafts/ }, { timeout: 5000 })],
  ['story editor', '/p/p-harbour/stories/p-harbour-s2', () => screen.findByRole('region', { name: 'Ready to publish?' }, { timeout: 5000 })],
  ['review queue', '/p/p-harbour/review', () => ready(/Review/)],
  ['site health', '/p/p-harbour/health', () => ready('Site health')],
  ['settings', '/p/p-harbour/settings', () => ready('Settings')],
]

describe.each(['light', 'dark'])('accessibility, %s theme', { timeout: 30_000 }, (theme) => {
  it.each(screens)('%s has no axe violations', async (_, path, loaded) => {
    document.documentElement.dataset.theme = theme
    renderApp(path, 'several')
    await loaded()
    // Let late data (counts, charts) arrive before checking.
    await new Promise((r) => setTimeout(r, 300))
    expect(await violations()).toEqual([])
  })

  it('update notice has no axe violations', async () => {
    document.documentElement.dataset.theme = theme
    renderApp('/p/p-harbour/dashboard', 'several', ['update'])
    await ready('Dashboard')
    await screen.findByRole('link', { name: /Download from GitHub/ }, { timeout: 5000 })
    await new Promise((r) => setTimeout(r, 300))
    expect(await violations()).toEqual([])
  })

  it('publish dialog with the checklist has no axe violations', async () => {
    document.documentElement.dataset.theme = theme
    const { user } = renderApp('/p/p-harbour/stories/p-harbour-s2', 'several')
    await user.click(await screen.findByRole('button', { name: 'Publish' }, { timeout: 5000 }))
    const dialog = await screen.findByRole('dialog', { name: 'Publish this story?' })
    await within(dialog).findByRole('region', { name: 'Before you publish' })
    expect(await violations(dialog)).toEqual([])
  })

  it('new story dialog has no axe violations', async () => {
    document.documentElement.dataset.theme = theme
    const { user } = renderApp('/p/p-harbour/stories', 'several')
    await user.click(await screen.findByRole('button', { name: /New story/ }, { timeout: 5000 }))
    const dialog = await screen.findByRole('dialog', { name: 'New story' })
    await waitFor(() => expect(within(dialog).getByRole('radio', { name: /Blank/ })).toBeChecked())
    expect(await violations(dialog)).toEqual([])
  })
})
