import { describe, expect, it } from 'vitest'
import { authorCaps, editorCaps, user, writerCaps } from '../api/mock/data'
import type { Issue, PostStatus } from '../api/types'
import { actionLabels, issueActions } from './issues'
import { canEditStory, canTrashStory, moves } from './publishing'

const story = (remoteStatus: PostStatus | '', authorId = 7) => ({ remoteStatus, status: (remoteStatus || 'draft') as PostStatus, authorId })
const labels = (caps: Record<string, boolean>, remote: PostStatus | '', picked = false, authorId = 7) => {
  const m = moves(user('A', 'a', caps), story(remote, authorId), picked)
  return [m.main?.label ?? null, ...m.more.map((x) => x.label)]
}

describe('publishing choices', () => {
  it('lets writers who cannot publish only submit', () => {
    expect(labels(writerCaps, '')).toEqual(['Submit for review', 'Save as draft on the site'])
    expect(labels(writerCaps, 'draft')).toEqual(['Submit for review', 'Save as draft on the site'])
    expect(labels(writerCaps, 'pending')).toEqual(['Update', 'Switch back to draft'])
    // A contributor cannot change a published story at all.
    expect(labels(writerCaps, 'publish')).toEqual([null])
  })

  it('offers publish and schedule to those who may publish', () => {
    expect(labels(authorCaps, '')).toEqual(['Publish', 'Schedule…', 'Save as draft on the site', 'Submit for review', 'Publish privately'])
    expect(labels(authorCaps, '', true)).toEqual(['Schedule', 'Publish now', 'Save as draft on the site', 'Submit for review', 'Publish privately'])
    expect(labels(editorCaps, 'pending', false, 99)).toEqual(['Publish', 'Schedule…', 'Switch back to draft', 'Publish privately'])
    expect(labels(authorCaps, 'future')).toEqual(['Update', 'Change the time…', 'Publish now', 'Switch back to draft', 'Publish privately'])
    expect(labels(authorCaps, 'publish')).toEqual(['Update', 'Switch back to draft', 'Make private'])
    expect(labels(authorCaps, 'private')).toEqual(['Update', 'Publish for everyone', 'Switch back to draft'])
  })

  it('asks before going live or coming down', () => {
    const m = moves(user('A', 'a', authorCaps), story('publish'))
    expect(m.main).toMatchObject({ status: 'publish' })
    expect(m.main?.goesLive).toBeFalsy()
    expect(m.more[0]).toMatchObject({ status: 'draft', takesDown: true })
    expect(moves(user('A', 'a', authorCaps), story('')).main).toMatchObject({ goesLive: true })
  })

  it("follows the rights for other people's and published stories", () => {
    const author = user('A', 'a', authorCaps)
    const editor = user('E', 'e', editorCaps)
    expect(canEditStory(author, story('draft', 99))).toBe(false)
    expect(labels(authorCaps, 'draft', false, 99)).toEqual([null])
    expect(canEditStory(editor, story('publish', 99))).toBe(true)
    expect(canTrashStory(author, story('publish'))).toBe(true)
    expect(canTrashStory(user('W', 'w', writerCaps), story('publish'))).toBe(false)
    expect(canTrashStory(user('W', 'w', writerCaps), story(''))).toBe(true)
  })

  it('never offers anything for a story in the trash', () => {
    expect(moves(user('A', 'a', editorCaps), { remoteStatus: 'publish', status: 'trash', authorId: 7 })).toEqual({ main: null, more: [] })
  })
})

describe('issue banners', () => {
  const issue = (code: string): Issue => ({ code, severity: 'error', title: 't', detail: 'd', fix: 'f' })
  it.each([
    ['missed_schedule', ['Publish now', 'Choose a new time']],
    ['conflict', ['Compare versions']],
    ['remote_gone', ['Keep as a new draft', 'Move to trash']],
    ['media_missing', ['Open the image library', 'Try again']],
    ['not_published', ['Publish now', 'Try again']],
    ['no_publish_capability', ['Submit for review instead']],
    ['rejected', ['Try again']],
    ['something_new', ['Try again']],
  ])('%s offers %j', (code, expected) => {
    expect(issueActions(issue(code)).map((a) => actionLabels[a])).toEqual(expected)
  })
  it('offers nothing when the desk took a story out of the account\'s hands', () => {
    expect(issueActions({ ...issue('no_edit_capability'), severity: 'warning' })).toEqual([])
    expect(issueActions(issue('no_edit_capability'))).toEqual(['retry'])
  })
})
