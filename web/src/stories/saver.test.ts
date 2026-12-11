import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ApiError, APP_STOPPED, type RequestOptions } from '../api/client'
import type { PostPatch } from '../api/stories'
import type { Post } from '../api/types'
import { listRescues } from './rescue'
import { IDLE_MS, MAX_WAIT_MS, StorySaver } from './saver'

const story = (over: Partial<Post> = {}): Post => ({
  id: 's1', profileId: 'p1', wpId: 0, title: 'पहला शीर्षक', content: '<p>one</p>', excerpt: '', slug: '',
  featuredMediaId: '', categories: [], tags: [], format: 'standard', sticky: false, meta: {},
  status: 'draft', remoteStatus: '', scheduledAt: null, authorId: 7, authorName: 'Asha', link: '', wordCount: 1,
  syncState: 'local', syncIssue: null, remoteModified: null, publishedAt: null,
  createdAt: '2026-12-10T10:00:00Z', updatedAt: '2026-12-10T10:00:00Z', revision: 1, ...over,
})

/** A pretend service. Requests stay open until `answer` is called, unless `auto` is set. */
function service(start = story()) {
  let stored = start
  const calls: PostPatch[] = []
  const history: { title: string; content: string }[] = []
  const open: (() => void)[] = []
  let failure: (() => ApiError) | null = null
  const s = {
    auto: true,
    calls,
    history,
    get stored() {
      return stored
    },
    /** Another window or the sync engine changes the story. */
    elsewhere(change: Partial<Post>) {
      stored = { ...stored, ...change, revision: stored.revision + 1 }
    },
    fail(f: (() => ApiError) | null) {
      failure = f
    },
    answer: () => open.shift()?.(),
    api: {
      get: vi.fn(async () => ({ ...stored })),
      save: vi.fn((_id: string, patch: PostPatch, _options?: RequestOptions) => {
        calls.push(patch)
        const settle = (resolve: (p: Post) => void, reject: (e: unknown) => void) => {
          if (failure) return reject(failure())
          if (patch.revision !== stored.revision) return reject(new ApiError(409, 'stale', 'Changed elsewhere.'))
          const { revision: _, reason, ...fields } = patch
          const changed = Object.entries(fields).some(([k, v]) => JSON.stringify(stored[k as keyof Post]) !== JSON.stringify(v))
          if (changed) stored = { ...stored, ...fields, revision: stored.revision + 1, updatedAt: new Date().toISOString() }
          // As the contract says: a manual save keeps the text as it is after the change.
          if (reason === 'manual') history.push({ title: stored.title, content: stored.content! })
          resolve({ ...stored })
        }
        return new Promise<Post>((resolve, reject) => (s.auto ? settle(resolve, reject) : open.push(() => settle(resolve, reject))))
      }),
    },
  }
  return s
}

function editor(text = '<p>one</p>') {
  const e = { text, composing: false, getContent: () => e.text, isComposing: () => e.composing }
  return e
}

const tick = (ms: number) => vi.advanceTimersByTimeAsync(ms)

beforeEach(() => vi.useFakeTimers())
afterEach(() => vi.useRealTimers())

function setup(start?: Post) {
  const svc = service(start)
  const saver = new StorySaver(svc.stored, svc.api)
  const ed = editor(svc.stored.content)
  const detach = saver.attach(ed)
  const type = (text: string) => {
    ed.text = text
    saver.textChanged()
  }
  return { svc, saver, ed, detach, type }
}

describe('autosave', () => {
  it('saves about a second after typing stops, with only the changed fields', async () => {
    const { svc, saver, type } = setup()
    type('<p>one two</p>')
    expect(saver.getView().save.kind).toBe('saving')
    await tick(IDLE_MS - 100)
    expect(svc.calls).toHaveLength(0)
    await tick(100)
    expect(svc.calls).toEqual([{ content: '<p>one two</p>', revision: 1, reason: 'autosave' }])
    expect(saver.getView().save.kind).toBe('saved')
    expect(saver.unsaved).toBe(false)
  })

  it('saves at least every ten seconds while typing goes on', async () => {
    const { svc, type } = setup()
    for (let t = 0; t < MAX_WAIT_MS + 500; t += 500) {
      type(`<p>${t}</p>`)
      await tick(500)
    }
    expect(svc.calls).toHaveLength(1)
  })

  it('waits while a word is being composed', async () => {
    const { svc, ed, type } = setup()
    ed.composing = true
    type('<p>नमस</p>')
    await tick(MAX_WAIT_MS * 2)
    expect(svc.calls).toHaveLength(0)
    ed.composing = false
    ed.text = '<p>नमस्ते</p>'
    await tick(300)
    expect(svc.calls.map((c) => c.content)).toEqual(['<p>नमस्ते</p>'])
  })

  it('sends one request at a time and keeps edits made during it', async () => {
    const { svc, saver, type } = setup()
    svc.auto = false
    type('<p>a</p>')
    await tick(IDLE_MS)
    type('<p>ab</p>')
    saver.change({ title: 'नया शीर्षक' })
    await tick(IDLE_MS * 3)
    expect(svc.calls).toHaveLength(1)
    svc.answer()
    await tick(0)
    expect(saver.unsaved).toBe(true)
    expect(saver.getView().fields.title).toBe('नया शीर्षक')
    await tick(IDLE_MS)
    expect(svc.calls).toHaveLength(2)
    expect(svc.calls[1]).toEqual({ content: '<p>ab</p>', title: 'नया शीर्षक', revision: 2, reason: 'autosave' })
    svc.answer()
    await tick(0)
    expect(svc.stored).toMatchObject({ content: '<p>ab</p>', title: 'नया शीर्षक', revision: 3 })
    expect(saver.getView().save.kind).toBe('saved')
  })

  it('does not send what equals the stored story', async () => {
    const { svc, saver, type } = setup()
    type('<p>one</p>')
    saver.change({ title: 'पहला शीर्षक', tags: [] })
    await tick(IDLE_MS)
    expect(svc.calls).toHaveLength(0)
    expect(saver.getView().save.kind).toBe('saved')
  })

  it('keeps the field as typed when the service tidies it', async () => {
    const { svc, saver } = setup()
    svc.api.save.mockImplementationOnce(async (_id, p) => ({ ...svc.stored, title: p.title!.trim(), revision: 2 }))
    saver.change({ title: 'Headline ' })
    await tick(IDLE_MS)
    expect(saver.getView().fields.title).toBe('Headline ')
    expect(saver.unsaved).toBe(false)
  })
})

describe('when the service does not answer', () => {
  it('keeps the text, makes an emergency copy and retries', async () => {
    const { svc, saver, type } = setup()
    svc.fail(() => new ApiError(0, APP_STOPPED, 'NewsDesk is not answering.'))
    type('<p>उम्मीद</p>')
    await tick(IDLE_MS)
    expect(saver.getView().save).toMatchObject({ kind: 'failed', stopped: true, kept: true })
    expect(listRescues({ postId: 's1' })[0]!.fields).toEqual({ content: '<p>उम्मीद</p>' })

    type('<p>उम्मीद है</p>')
    await tick(IDLE_MS)
    expect(listRescues({ postId: 's1' })[0]!.fields.content).toBe('<p>उम्मीद है</p>')

    svc.fail(null)
    await tick(20_000)
    expect(svc.stored.content).toBe('<p>उम्मीद है</p>')
    expect(saver.getView().save.kind).toBe('saved')
    expect(listRescues({ postId: 's1' })).toEqual([])
  })

  it('does not retry a refusal until something changes', async () => {
    const { svc, saver } = setup()
    svc.fail(() => new ApiError(400, 'invalid', 'Too long.'))
    saver.change({ title: 'x' })
    await tick(IDLE_MS)
    await tick(60_000)
    expect(svc.calls).toHaveLength(1)
    svc.fail(null)
    saver.change({ title: 'y' })
    await tick(IDLE_MS)
    expect(svc.stored.title).toBe('y')
  })
})

describe('leaving', () => {
  it('saves what the editor holds when it goes away, even after the screen is gone', async () => {
    const { svc, saver, detach, ed } = setup()
    ed.text = '<p>last words</p>'
    saver.textChanged()
    detach()
    await tick(0)
    expect(svc.calls).toEqual([{ content: '<p>last words</p>', revision: 1, reason: 'autosave' }])
    expect(svc.api.save.mock.lastCall![2]).toEqual({ keepalive: true })
    // A screen that opens the story again shows the latest text.
    expect(saver.getView().load.content).toBe('<p>last words</p>')
  })

  it('leaves big stories to the emergency copy instead of keepalive', async () => {
    const { svc, saver, ed } = setup()
    ed.text = `<p>${'क'.repeat(30_000)}</p>`
    saver.textChanged()
    saver.leave()
    expect(listRescues({ postId: 's1' })).toHaveLength(1)
    await tick(0)
    expect(svc.api.save.mock.lastCall![2]).toEqual({ keepalive: false })
  })

  it('saves during composition when the page goes away', async () => {
    const { svc, saver, ed } = setup()
    ed.composing = true
    ed.text = '<p>अधूरा</p>'
    saver.textChanged()
    saver.leave()
    await tick(0)
    expect(svc.stored.content).toBe('<p>अधूरा</p>')
  })
})

describe('changes from elsewhere', () => {
  it('reloads quietly when nothing is unsaved', async () => {
    const { svc, saver } = setup()
    svc.elsewhere({ content: '<p>from the site</p>' })
    await saver.refresh()
    expect(saver.getView().load).toEqual({ key: 2, content: '<p>from the site</p>' })
  })

  it('does not reload for its own save', async () => {
    const { saver, type } = setup()
    type('<p>mine</p>')
    await tick(IDLE_MS)
    await saver.refresh()
    expect(saver.getView().load.key).toBe(1)
  })

  it('takes new sync fields but not new text while something is unsaved', async () => {
    const { svc, saver, type } = setup()
    svc.elsewhere({ content: '<p>other</p>', syncState: 'queued' })
    type('<p>mine</p>')
    await saver.refresh()
    expect(saver.getView().load.key).toBe(1)
    expect(saver.getView().post.syncState).toBe('queued')
  })

  it('joins changes to different fields without asking', async () => {
    const { svc, saver, type } = setup()
    svc.elsewhere({ tags: ['बाढ़'] })
    type('<p>mine</p>')
    await tick(IDLE_MS)
    expect(svc.stored).toMatchObject({ content: '<p>mine</p>', tags: ['बाढ़'], revision: 3 })
    expect(saver.getView().fields.tags).toEqual(['बाढ़'])
  })

  it('keeps my text when the sync only replaced image addresses', async () => {
    const local = '<!-- wp:image {"id":"nd:m1"} --><figure><img src="newsdesk-media://m1" class="wp-image-nd:m1"/></figure><!-- /wp:image -->'
    const { svc, saver, type } = setup(story({ content: local }))
    svc.elsewhere({ content: local.replace('"nd:m1"', '55').replace('newsdesk-media://m1', 'https://x/a.jpg').replace('wp-image-nd:m1', 'wp-image-55') })
    type(`${local}<p>more</p>`)
    await tick(IDLE_MS)
    expect(saver.getView().save.kind).toBe('saved')
    expect(svc.stored.content).toBe(`${local}<p>more</p>`)
  })

  it('asks when both sides changed the same field, and keeps the unchosen text in the history', async () => {
    const { svc, saver, type } = setup()
    svc.elsewhere({ content: '<p>theirs</p>' })
    type('<p>mine</p>')
    await tick(IDLE_MS)
    const clash = saver.getView().save
    expect(clash).toMatchObject({ kind: 'clash', fields: ['content'], latest: { content: '<p>theirs</p>' } })
    expect(listRescues({ postId: 's1' })[0]!.fields.content).toBe('<p>mine</p>')
    // Typing on does not send anything while the question is open.
    type('<p>mine, more</p>')
    await tick(MAX_WAIT_MS)
    expect(svc.calls).toHaveLength(1)

    expect(await saver.resolve('theirs')).toBe(true)
    expect(svc.stored.content).toBe('<p>theirs</p>')
    expect(svc.history.map((h) => h.content)).toContain('<p>mine, more</p>')
    expect(saver.getView().load.content).toBe('<p>theirs</p>')
    expect(saver.unsaved).toBe(false)
  })

  it('keeps mine when asked, with theirs in the history', async () => {
    const { svc, saver, type } = setup()
    svc.elsewhere({ content: '<p>theirs</p>' })
    type('<p>mine</p>')
    await tick(IDLE_MS)
    expect(await saver.resolve('mine')).toBe(true)
    expect(svc.stored.content).toBe('<p>mine</p>')
    expect(svc.history.map((h) => h.content)).toContain('<p>theirs</p>')
    expect(saver.getView().load.key).toBe(1)
  })
})

describe('actions', () => {
  it('saves before submitting and submits the latest revision', async () => {
    const { svc, saver, type } = setup()
    type('<p>final</p>')
    const submit = vi.fn(async (p: Post) => ({ ...p, syncState: 'queued' as const }))
    const after = await saver.act(submit, true)
    expect(svc.calls).toHaveLength(1)
    expect(submit.mock.calls[0]![0].revision).toBe(2)
    expect(after.syncState).toBe('queued')
  })

  it('does not submit when saving fails', async () => {
    const { svc, saver, type } = setup()
    svc.fail(() => new ApiError(0, APP_STOPPED, 'Not answering.'))
    type('<p>final</p>')
    const submit = vi.fn(async (p: Post) => p)
    await expect(saver.act(submit, true)).rejects.toThrow()
    expect(submit).not.toHaveBeenCalled()
    expect(saver.unsaved).toBe(true)
  })

  it('puts an older version back after keeping the present text', async () => {
    const { svc, saver, type } = setup()
    type('<p>now</p>')
    expect(await saver.replaceText({ title: 'old', content: '<p>old</p>' })).toBe(true)
    expect(svc.history).toContainEqual({ title: 'पहला शीर्षक', content: '<p>now</p>' })
    expect(svc.stored).toMatchObject({ title: 'old', content: '<p>old</p>' })
    expect(saver.getView().load.content).toBe('<p>old</p>')
  })
})

describe('a broken editor', () => {
  it('keeps the text read before when the editor can no longer be read', async () => {
    const { svc, saver, ed, type } = setup()
    svc.auto = false
    type('<p>typed before the crash</p>')
    await tick(IDLE_MS) // read and sent, not yet answered
    ed.getContent = () => {
      throw new Error('editor broke')
    }
    saver.textChanged()
    expect(saver.currentText().content).toBe('<p>typed before the crash</p>')
    ;(ed as { getContent: () => string | null }).getContent = () => null
    saver.textChanged()
    expect(saver.currentText().content).toBe('<p>typed before the crash</p>')
    svc.answer()
    await tick(IDLE_MS * 2)
    expect(svc.stored.content).toBe('<p>typed before the crash</p>')
  })
})
