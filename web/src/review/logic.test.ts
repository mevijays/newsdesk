import { describe, expect, it } from 'vitest'
import { authorCaps, editorCaps, user, writerCaps } from '../api/mock/data'
import type { RemoteRevision, ReviewNote } from '../api/types'
import { defaultBase, isReviewing, lastDecision, noteDelivery, oldestFirst, personName, writerState } from './logic'

const editor = { ...user('Asha', 'asha', editorCaps), id: 7 }
const writer = { ...user('Rahul', 'rahul', writerCaps), id: 12 }
const story = (over: Partial<{ status: 'draft' | 'pending' | 'publish' | 'future'; remoteStatus: '' | 'draft' | 'pending' | 'publish'; authorId: number; wpId: number }> = {}) => ({
  status: 'pending' as const, remoteStatus: 'pending' as const, authorId: 12, wpId: 40, ...over,
})
const at = (h: number) => new Date(Date.UTC(2026, 11, 10, h)).toISOString()
const note = (kind: ReviewNote['kind'], h: number, authorId = 7): ReviewNote => ({
  id: h, postId: 'x', remoteId: 1, authorId, authorName: 'N', kind, body: 'b', createdAt: at(h),
})
const rev = (id: number, authorId: number, h: number): RemoteRevision => ({ id, authorId, date: at(h), title: '', content: '', excerpt: '' })

describe('who reviews', () => {
  it('needs both rights, someone else’s story, and the story waiting on the site', () => {
    expect(isReviewing(editor, story())).toBe(true)
    expect(isReviewing({ ...user('Custom', 'c', { edit_others_posts: true, publish_posts: true }), id: 3 }, story())).toBe(true)
    expect(isReviewing({ ...user('A', 'a', authorCaps), id: 3 }, story())).toBe(false)
    expect(isReviewing(editor, story({ authorId: 7 }))).toBe(false)
    expect(isReviewing(editor, story({ wpId: 0, remoteStatus: '' }))).toBe(false)
    // Submitted here but not yet on the site.
    expect(isReviewing(editor, story({ remoteStatus: 'draft' }))).toBe(false)
  })
})

describe('the writer’s view', () => {
  it('follows the story from review to returned and approved', () => {
    expect(writerState(writer, story(), [])).toEqual({ kind: 'review' })
    const returned = note('returned', 3)
    expect(writerState(writer, story({ status: 'draft', remoteStatus: 'draft' }), [note('note', 1), returned, note('note', 4, 12)])).toEqual({ kind: 'returned', note: returned })
    const approved = note('approved', 6)
    expect(writerState(writer, story({ status: 'publish', remoteStatus: 'publish' }), [returned, approved])).toEqual({ kind: 'approved', note: approved })
    // Back in review after a return: the return no longer shows.
    expect(writerState(writer, story(), [returned])).toEqual({ kind: 'review' })
    expect(writerState(writer, story({ status: 'draft', remoteStatus: 'draft' }), [])).toBeNull()
    expect(lastDecision([note('note', 1)])).toBeNull()
  })
})

describe('what to compare with', () => {
  it('takes the version that was returned', () => {
    const revisions = [rev(9, 12, 8), rev(8, 7, 3), rev(7, 12, 2)]
    expect(defaultBase(revisions, [note('returned', 3)])).toBe(8)
    // The site may save the revision a few seconds after the note.
    expect(defaultBase([rev(9, 12, 8), { ...rev(8, 12, 3), date: new Date(Date.parse(at(3)) + 20_000).toISOString() }], [note('returned', 3)])).toBe(8)
  })

  it('else the newest version by someone else, else nothing', () => {
    expect(defaultBase([rev(9, 12, 8), rev(8, 12, 7), rev(7, 7, 2), rev(6, 15, 1)], [])).toBe(7)
    expect(defaultBase([rev(9, 12, 8), rev(8, 12, 7)], [])).toBeNull()
    expect(defaultBase([], [])).toBeNull()
  })
})

it('names people and says where notes are', () => {
  const post = { authorId: 12, authorName: 'Rahul' }
  expect(personName(7, editor, post, [])).toBe('you')
  expect(personName(12, editor, post, [])).toBe('Rahul')
  expect(personName(15, editor, post, [{ ...note('note', 1, 15), authorName: 'Priya' }])).toBe('Priya')
  expect(personName(99, editor, post, [])).toBe('someone else')
  expect(noteDelivery({ ...note('note', 1), remoteId: 0 }, { hasCompanion: true })).toBe('Waiting to be sent')
  expect(noteDelivery({ ...note('note', 1), remoteId: 0 }, { hasCompanion: false })).toBe('Only on this computer')
  expect(noteDelivery(note('note', 1), { hasCompanion: false })).toBeNull()
})

it('puts the oldest waiting story first', () => {
  const list = [
    { id: 'a', remoteModified: at(5), updatedAt: at(9) },
    { id: 'b', remoteModified: null, updatedAt: at(1) },
    { id: 'c', remoteModified: at(3), updatedAt: at(3) },
  ]
  expect(oldestFirst(list).map((x) => x.id)).toEqual(['b', 'c', 'a'])
})
