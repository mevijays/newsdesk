import { describe, expect, it, vi } from 'vitest'

vi.mock('../api/stories', () => ({
  stories: {
    // 450 stories in review; the service gives at most 200 a page.
    list: vi.fn(async (_profile: string, q: { limit: number; offset?: number }) => {
      if (q.limit > 200) throw new Error('limit too big')
      const all = Array.from({ length: 450 }, (_, i) => ({ id: `s${i}` }))
      const from = q.offset ?? 0
      return { items: all.slice(from, from + q.limit), total: all.length }
    }),
  },
}))

import { stories } from '../api/stories'
import { pendingStories } from './api'

describe('pendingStories', () => {
  it('reads every page within the service limit', async () => {
    const got = await pendingStories('p1')
    expect(got).toHaveLength(450)
    expect(new Set(got.map((p) => p.id)).size).toBe(450)
    expect(vi.mocked(stories.list)).toHaveBeenCalledTimes(3)
  })
})
