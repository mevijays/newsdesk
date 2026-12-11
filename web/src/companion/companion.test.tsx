import { act, cleanup, render, renderHook, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useState } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { createMockFetch } from '../api/mock/server'
import { editorCaps, user, writerCaps } from '../api/mock/data'
import type { PostLock, PostMeta } from '../api/types'
import { abilities } from '../lib/abilities'
import { renderApp } from '../test/render'
import { forgetSavers } from '../stories/registry'
import { LockNotice } from './LockNotice'
import { SEOSection } from './SEOSection'
import { descriptionAdvice, destination, seoOf, titleAdvice, visibleLength, withSEO } from './seo'
import { LOCK_MS, useEditLock } from './useEditLock'

afterEach(() => {
  vi.useRealTimers()
  vi.unstubAllGlobals()
  forgetSavers()
})

describe('SEO fields', () => {
  it('reads and changes meta.seo without touching other keys', () => {
    expect(seoOf({ language: 'hi' })).toMatchObject({ title: '', known: false })
    const meta: PostMeta = { language: 'hi', seo: { plugin: 'yoast', title: 'A', description: 'B', focusKeyword: 'k' } }
    expect(seoOf(meta)).toMatchObject({ plugin: 'yoast', title: 'A', known: true })
    expect(withSEO(meta, { title: 'New' })).toEqual({ language: 'hi', seo: { plugin: 'yoast', title: 'New', description: 'B', focusKeyword: 'k' } })
    // A story that was never synced gets no plugin name: the site sets it.
    expect(withSEO({}, { focusKeyword: 'chunav' })).toEqual({ seo: { title: '', description: '', focusKeyword: 'chunav' } })
    expect(seoOf({ seo: 'broken' as never })).toMatchObject({ known: false })
  })

  it('counts Hindi letters as readers see them and gives length advice', () => {
    expect(visibleLength('चुनाव')).toBe(3)
    expect(titleAdvice('', 'Headline').tone).toBe('neutral')
    expect(titleAdvice('चुनाव नतीजे 2026: हर सीट का हाल', '').tone).toBe('ok')
    expect(titleAdvice('x'.repeat(61), '').text).toMatch(/61 characters/)
    expect(descriptionAdvice('short').tone).toBe('warn')
    expect(descriptionAdvice('Aaj ke chunav results, seat by seat, with the latest numbers from every district of the state').tone).toBe('ok')
    expect(descriptionAdvice('y'.repeat(200)).tone).toBe('warn')
  })

  it('names the plugin that gets them', () => {
    expect(destination(seoOf({ seo: { plugin: 'rankmath', title: '', description: '', focusKeyword: '' } }))).toMatch(/Rank Math/)
    expect(destination(seoOf({ seo: { plugin: 'none', title: '', description: '', focusKeyword: '' } }))).toMatch(/stay on this computer/)
    expect(destination(seoOf({}))).toMatch(/if it has one/)
  })

  it('edits the fields with labels and keeps the description on one line', async () => {
    const changes: PostMeta[] = []
    function Host() {
      const [meta, setMeta] = useState<PostMeta>({ language: 'hinglish', seo: { plugin: 'yoast', title: '', description: '', focusKeyword: '' } })
      return (
        <SEOSection
          meta={meta}
          headline="Chunav ke nateeje"
          readOnly={false}
          onChange={(m) => {
            changes.push(m)
            setMeta(m)
          }}
        />
      )
    }
    render(<Host />)
    const u = userEvent.setup()
    expect(screen.getByText(/Sent to Yoast SEO/)).toBeVisible()
    expect(screen.getByRole('textbox', { name: 'SEO title' })).toHaveAttribute('placeholder', 'Chunav ke nateeje')
    await u.type(screen.getByRole('textbox', { name: 'Description for search results' }), 'Line one{Enter}line two')
    await u.type(screen.getByRole('textbox', { name: 'Focus keyword' }), 'chunav')
    const last = changes.at(-1)!
    expect(last.language).toBe('hinglish')
    expect(last.seo).toEqual({ plugin: 'yoast', title: '', description: 'Line one line two', focusKeyword: 'chunav' })
    expect(screen.getByText(/A little short/)).toBeVisible()
  })
})

describe('edit lock', () => {
  it('shows a calm notice only when someone else holds it', () => {
    const held: PostLock = { known: true, held: true, userId: 3, name: 'Ravi', since: null }
    const { rerender } = render(<LockNotice lock={held} />)
    expect(screen.getByRole('status')).toHaveTextContent('Ravi is editing this on the site. Changes you both make will need comparing.')
    rerender(<LockNotice lock={{ ...held, held: false }} />)
    expect(screen.queryByRole('status')).not.toBeInTheDocument()
    rerender(<LockNotice lock={{ ...held, name: '' }} />)
    expect(screen.getByRole('status')).toHaveTextContent(/^Someone is editing/)
    rerender(<LockNotice lock={null} />)
    expect(screen.queryByRole('status')).not.toBeInTheDocument()
  })

  it('takes the lock about once a minute, and never without the plugin', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    const mock = createMockFetch({ scenario: 'several', latency: 0 })
    const posts: string[] = []
    vi.stubGlobal('fetch', (input: string, init?: RequestInit) => {
      if (String(input).endsWith('/lock')) posts.push(`${init?.method} ${input}`)
      return mock(input, init)
    })
    const { result, unmount } = renderHook(() => useEditLock('p-harbour-s1', { hasCompanion: true }))
    await waitFor(() => expect(result.current?.held).toBe(true))
    expect(result.current?.name).toBe('Ravi Kumar')
    expect(posts).toEqual(['POST /api/posts/p-harbour-s1/lock'])
    await act(() => vi.advanceTimersByTimeAsync(LOCK_MS))
    expect(posts).toHaveLength(2)
    unmount()
    await act(() => vi.advanceTimersByTimeAsync(3 * LOCK_MS))
    expect(posts).toHaveLength(2)

    renderHook(() => useEditLock('p-valley-s1', { hasCompanion: false }))
    await act(() => vi.advanceTimersByTimeAsync(2 * LOCK_MS))
    expect(posts).toHaveLength(2)
  })

  it('stops asking when the site says the plugin is gone', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    let calls = 0
    vi.stubGlobal('fetch', async () => {
      calls++
      return Response.json({ error: { code: 'no_companion', message: 'No plugin' } }, { status: 422 })
    })
    const { result } = renderHook(() => useEditLock('p-harbour-s3', { hasCompanion: true }))
    await waitFor(() => expect(calls).toBe(1))
    await act(() => vi.advanceTimersByTimeAsync(3 * LOCK_MS))
    expect(calls).toBe(1)
    expect(result.current).toBeNull()
  })

  it('shows the notice on the story screen of a site with the plugin', { timeout: 15_000 }, async () => {
    renderApp('/p/p-harbour/stories/p-harbour-s1', 'several')
    expect(await screen.findByText(/is editing this on the site/, {}, { timeout: 5000 })).toHaveTextContent('Ravi Kumar is editing this on the site.')
  })

  it('shows the SEO section only for sites with the plugin', { timeout: 20_000 }, async () => {
    renderApp('/p/p-harbour/stories/p-harbour-s1', 'several')
    await screen.findByRole('textbox', { name: 'Headline' }, { timeout: 5000 })
    const section = screen.getByText('Search engines (SEO)').closest('details')!
    expect((within(section).getByRole('textbox', { name: 'SEO title' }) as HTMLInputElement).value).toMatch(/Live updates$/)
    expect(within(section).getByText(/Sent to Yoast SEO/)).toBeInTheDocument()
    cleanup()
    forgetSavers()
    renderApp('/p/p-valley/stories/p-valley-s1', 'several')
    await screen.findByRole('textbox', { name: 'Headline' }, { timeout: 5000 })
    expect(screen.queryByText('Search engines (SEO)')).not.toBeInTheDocument()
  })
})

describe('News Writer advice', () => {
  it('suggests the role to writers who cannot upload images', () => {
    const writer = user('A', 'a', writerCaps)
    expect(abilities(writer, { hasCompanion: true }).find((a) => a.id === 'upload')!.text).toMatch(/News Writer role, which can/)
    expect(abilities(writer).find((a) => a.id === 'upload')!.text).toMatch(/News Writer from the NewsDesk Companion plugin/)
    expect(abilities(user('B', 'b', editorCaps), { hasCompanion: true }).find((a) => a.id === 'upload')!.text).toBe('Upload images')
  })
})
