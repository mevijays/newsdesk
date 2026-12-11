import type { Post, PostStatus, RemoteUser } from '../api/types'
import { can } from '../lib/abilities'

export type SendStatus = Exclude<PostStatus, 'trash'>

export interface Move {
  id: string
  label: string
  status: SendStatus
  /** Asks for a date and time first. */
  pickTime?: boolean
  /** Ask before: it puts the story in front of readers. */
  goesLive?: boolean
  /** Ask before: it takes the story off the site. */
  takesDown?: boolean
}

type Story = Pick<Post, 'authorId' | 'remoteStatus' | 'status'>

const LIVE: string[] = ['publish', 'future', 'private']

/** WordPress's own rule for editing a story, by capability. */
export function canEditStory(user: RemoteUser, post: Story): boolean {
  if (!can(user, 'edit_posts')) return false
  const mine = post.authorId === user.id || post.authorId === 0
  if (!mine && !can(user, 'edit_others_posts')) return false
  if (post.remoteStatus === 'publish' || post.remoteStatus === 'future') return can(user, 'edit_published_posts')
  if (post.remoteStatus === 'private') return mine || can(user, 'edit_private_posts')
  return true
}

export function canTrashStory(user: RemoteUser, post: Story): boolean {
  if (!post.remoteStatus) return post.authorId === user.id || can(user, 'delete_others_posts')
  const mine = post.authorId === user.id
  if (!mine && !can(user, 'delete_others_posts')) return false
  if (LIVE.includes(post.remoteStatus)) return can(user, 'delete_published_posts')
  return can(user, 'delete_posts')
}

/** Sticky stories need the same rights as WordPress asks for. */
export const canMakeSticky = (user: RemoteUser) => can(user, 'edit_others_posts') && can(user, 'publish_posts')

const draftOnSite: Move = { id: 'draft', label: 'Save as draft on the site', status: 'draft' }
const backToDraft: Move = { id: 'draft', label: 'Switch back to draft', status: 'draft', takesDown: true }
const review: Move = { id: 'pending', label: 'Submit for review', status: 'pending' }
const publishNow: Move = { id: 'publish', label: 'Publish now', status: 'publish', goesLive: true }
const schedule: Move = { id: 'schedule', label: 'Schedule…', status: 'future', pickTime: true, goesLive: true }
const makePrivate: Move = { id: 'private', label: 'Publish privately', status: 'private' }
const update = (status: SendStatus): Move => ({ id: 'update', label: 'Update', status })

/**
 * The main button and the menu beside it, from what the site has now and what the account may do.
 * `timePicked` is true once the writer has chosen a publishing time in the side panel.
 */
export function moves(user: RemoteUser, post: Story, timePicked = false): { main: Move | null; more: Move[] } {
  if (post.status === 'trash' || !canEditStory(user, post)) return { main: null, more: [] }
  const remote = post.remoteStatus
  if (!can(user, 'publish_posts')) {
    if (remote === 'pending') return { main: update('pending'), more: [{ ...backToDraft, takesDown: false }] }
    if (LIVE.includes(remote)) return { main: update(remote as SendStatus), more: [] }
    return { main: review, more: [draftOnSite] }
  }
  switch (remote) {
    case 'future':
      return { main: update('future'), more: [{ ...schedule, label: 'Change the time…' }, publishNow, backToDraft, makePrivate] }
    case 'publish':
      return { main: update('publish'), more: [backToDraft, { ...makePrivate, label: 'Make private' }] }
    case 'private':
      return { main: update('private'), more: [{ ...publishNow, label: 'Publish for everyone' }, backToDraft] }
  }
  const first = timePicked ? { ...schedule, label: 'Schedule' } : { ...publishNow, label: 'Publish' }
  const second = timePicked ? publishNow : schedule
  const keep = remote === 'pending' ? { ...backToDraft, takesDown: false } : draftOnSite
  return { main: first, more: [second, keep, ...(remote === 'pending' ? [] : [review]), makePrivate] }
}
