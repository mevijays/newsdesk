import { afterEach, describe, expect, it, vi } from 'vitest'
import type { Post } from '../api/types'
import { forgetSavers, openSaver, saverFor, watchPage } from './registry'
import { listRescues } from './rescue'

vi.mock('../api/stories', () => ({
  stories: {
    get: vi.fn(),
    // Never answers, like a request cut off when the page goes away.
    save: vi.fn(() => new Promise(() => {})),
  },
}))

const post = { id: 'r1', profileId: 'p1', title: 'Headline', content: '<p>one</p>', excerpt: '', slug: '', featuredMediaId: '', categories: [], tags: [],
  format: 'standard', sticky: false, meta: {}, status: 'draft', revision: 1, updatedAt: '2026-12-10T10:00:00Z' } as unknown as Post

describe('open stories', () => {
  afterEach(() => forgetSavers())

  it('keeps a story a screen mounted twice (React development mode) and rescues its text when the page goes', () => {
    watchPage()
    const saver = saverFor(post)
    const text = { content: '<p>one</p>' }
    const source = { getContent: () => text.content, isComposing: () => false }
    saver.attach(source)() // first mount, then unmount
    expect(openSaver('r1')).toBeUndefined()
    saver.attach(source) // second mount
    expect(openSaver('r1')).toBe(saver)

    text.content = '<p>one two</p>'
    saver.textChanged()
    window.dispatchEvent(new Event('pagehide'))
    expect(listRescues({ postId: 'r1' })[0]?.fields.content).toBe('<p>one two</p>')
  })
})
