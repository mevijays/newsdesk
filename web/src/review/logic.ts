import type { Post, Profile, RemoteRevision, RemoteUser, ReviewNote } from '../api/types'
import { canReview } from '../lib/abilities'

type Story = Pick<Post, 'status' | 'remoteStatus' | 'authorId' | 'wpId'>

/** The story waits on the site for this account to approve or return it. */
export const isReviewing = (user: RemoteUser, p: Story) =>
  canReview(user) && p.wpId > 0 && p.status === 'pending' && p.remoteStatus === 'pending' && p.authorId !== user.id

const newest = (notes: ReviewNote[], keep: (n: ReviewNote) => boolean) => [...notes].reverse().find(keep) ?? null

/** The newest approval or return, if any. */
export const lastDecision = (notes: ReviewNote[]): ReviewNote | null => newest(notes, (n) => n.kind !== 'note')

export type WriterState = { kind: 'review' } | { kind: 'returned' | 'approved'; note: ReviewNote } | null

/** What the person who sent the story should see about its review. */
export function writerState(user: RemoteUser, post: Story, notes: ReviewNote[]): WriterState {
  if (isReviewing(user, post)) return null
  if (post.status === 'pending' && post.remoteStatus === 'pending') return { kind: 'review' }
  const d = lastDecision(notes)
  if (d?.kind === 'returned' && post.status === 'draft') return { kind: 'returned', note: d }
  if (d?.kind === 'approved' && (post.status === 'publish' || post.status === 'future')) return { kind: 'approved', note: d }
  return null
}

/** WordPress and this computer may disagree a little about the time. */
const SLACK_MS = 60_000

/**
 * The site's version to compare the story with, from revisions newest first: the version
 * last returned to the writer, else the newest one by someone other than the latest author.
 * Null when there is nothing earlier worth comparing with.
 */
export function defaultBase(revisions: RemoteRevision[], notes: ReviewNote[]): number | null {
  const returned = newest(notes, (n) => n.kind === 'returned')
  if (returned) {
    const at = Date.parse(returned.createdAt) + SLACK_MS
    const r = revisions.find((x) => Date.parse(x.date) <= at)
    if (r) return r.id
  }
  const latest = revisions[0]?.authorId
  return revisions.find((r) => r.authorId !== latest)?.id ?? null
}

/** A name for an account, from what this computer knows. */
export function personName(id: number, user: RemoteUser, post: Pick<Post, 'authorId' | 'authorName'>, notes: ReviewNote[]): string {
  if (id === user.id) return 'you'
  if (id === post.authorId && post.authorName) return post.authorName
  return notes.find((n) => n.authorId === id && n.authorName)?.authorName ?? 'someone else'
}

/** Whether a note has reached the site, in the reader's words. Null once it has. */
export function noteDelivery(n: ReviewNote, profile: Pick<Profile, 'hasCompanion'>): string | null {
  if (n.remoteId > 0) return null
  return profile.hasCompanion ? 'Waiting to be sent' : 'Only on this computer'
}

/** When the story was sent for review, as well as this computer knows. */
export const submittedAt = (p: Pick<Post, 'remoteModified' | 'updatedAt'>) => p.remoteModified ?? p.updatedAt

/** The review queue: the oldest waiting first. */
export const oldestFirst = <T extends Pick<Post, 'remoteModified' | 'updatedAt'>>(list: T[]) =>
  [...list].sort((a, b) => Date.parse(submittedAt(a)) - Date.parse(submittedAt(b)))
