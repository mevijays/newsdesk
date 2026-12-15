// The checklist with link checks, against the mock service's link checker.

import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { createMockFetch } from '../../api/mock/server'
import { Checklist, useChecklist } from './Checklist'
import type { FixTarget } from './rules'
import { forgetLinkChecks } from './useLinkCheck'

afterEach(() => {
  forgetLinkChecks()
  vi.unstubAllGlobals()
})

const story = (content: string) => ({
  title: 'Rain closes schools',
  content,
  excerpt: 'Schools are shut.',
  featuredMediaId: '',
  categories: [],
  meta: { language: 'en' as const },
})

function Harness({ content, onFix }: { content: string; onFix?: (t: FixTarget) => void }) {
  const list = useChecklist({ story: story(content), featured: null, categories: [], profile: { hasCompanion: false, siteUrl: 'https://harbour.example' } })
  return <Checklist list={list} title="Before you publish" onFix={onFix} />
}

const para = (html: string) => `<!-- wp:paragraph -->\n<p>${html}</p>\n<!-- /wp:paragraph -->`

function mockService({ offline = false } = {}) {
  const mock = createMockFetch({ scenario: 'several', latency: 0, approveAfter: 0 })
  const sent: string[][] = []
  vi.stubGlobal('fetch', (input: string, init?: RequestInit) => {
    if (input === '/api/links/check') {
      sent.push((JSON.parse(String(init?.body)) as { urls: string[] }).urls)
      if (offline) return Promise.resolve(Response.json({ error: { code: 'offline', message: 'No internet.' } }, { status: 503 }))
    }
    return mock(input, init)
  })
  return sent
}

describe('link checks in the checklist', () => {
  it('names the broken link and its text, lists unchecked links quietly, and says when it checked', async () => {
    const sent = mockService()
    const fixes: FixTarget[] = []
    render(
      <Harness
        content={para('See <a href="https://imd.example/missing-report">the report</a>, <a href="https://x.example/private">a paid page</a> and <a href="https://ok.example/">a good one</a>. <a href="https://ok.example/#top">Again</a>.')}
        onFix={(t) => fixes.push(t)}
      />,
    )
    const region = screen.getByRole('region', { name: 'Before you publish' })
    expect(await within(region).findByText('A link does not work: the page is not there.')).toBeVisible()
    expect(within(region).getByText('“the report”')).toBeVisible()
    expect(within(region).getByText(/Links checked just now/)).toBeVisible()
    expect(within(region).getByText(/not checked: its site does not allow checks/)).toBeInTheDocument()
    // The same page twice is asked once.
    expect(sent).toEqual([['https://imd.example/missing-report', 'https://x.example/private', 'https://ok.example/']])

    await userEvent.click(within(region).getByRole('button', { name: /^Fix: A link does not work/ }))
    expect(fixes).toEqual([{ kind: 'link', href: 'https://imd.example/missing-report' }])
  })

  it('says links were not checked when this computer is offline, and does not block', async () => {
    mockService({ offline: true })
    render(<Harness content={para('<a href="https://imd.example/report">report</a>')} />)
    expect(await screen.findByText('Links are not checked while this computer is offline.')).toBeVisible()
    expect(screen.queryByText(/A link does not work/)).not.toBeInTheDocument()
  })

  it('reads a link with no address as a problem without asking the service', async () => {
    const sent = mockService()
    render(<Harness content={para('Read <a href="">this</a>.')} />)
    await waitFor(() => expect(screen.getByText('1 link has no address.')).toBeVisible())
    expect(sent).toEqual([])
  })
})
