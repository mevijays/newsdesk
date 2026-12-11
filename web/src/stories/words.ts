import type { Post, PostStatus, SyncState } from '../api/types'

type Tone = 'neutral' | 'ok' | 'warn' | 'danger'

export const statusWords: Record<PostStatus, string> = {
  draft: 'Draft',
  pending: 'In review',
  future: 'Scheduled',
  publish: 'Published',
  private: 'Private',
  trash: 'In the trash',
}

const coming: Partial<Record<PostStatus, string>> = {
  pending: 'Goes to review',
  future: 'Will be scheduled',
  publish: 'Will be published',
  private: 'Will be private',
  draft: 'Will be a draft',
}

/** What the story is, or what it becomes once it has been sent. */
export function statusText(p: Pick<Post, 'status' | 'remoteStatus' | 'syncState'>): string {
  if (p.syncState === 'queued' && p.status !== p.remoteStatus && coming[p.status]) return coming[p.status]!
  return statusWords[p.status]
}

export const statusTone = (s: PostStatus): Tone =>
  s === 'publish' ? 'ok' : s === 'future' ? 'warn' : s === 'trash' ? 'danger' : 'neutral'

export const syncWords: Record<SyncState, { text: string; tone: Tone; icon: string }> = {
  local: { text: 'Only on this computer', tone: 'neutral', icon: 'laptop' },
  dirty: { text: 'Changes not sent yet', tone: 'neutral', icon: 'pencil' },
  queued: { text: 'Waiting to be sent', tone: 'warn', icon: 'clock-o' },
  synced: { text: 'On the site', tone: 'ok', icon: 'check' },
  conflict: { text: 'Changed on both sides', tone: 'danger', icon: 'exclamation-triangle' },
  error: { text: 'Needs your attention', tone: 'danger', icon: 'exclamation-circle' },
}

export const needsAttention = (p: Pick<Post, 'syncState'>) => p.syncState === 'conflict' || p.syncState === 'error'

export const headline = (title: string) => title.trim() || 'Untitled story'
