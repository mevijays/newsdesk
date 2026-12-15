import { Link, Navigate, useSearchParams } from 'react-router'
import { errorText } from '../api/client'
import type { Post, Profile, ReviewNote } from '../api/types'
import { can, canReview } from '../lib/abilities'
import { siteWhen } from '../lib/siteTime'
import { langOf, whenUsed } from '../lib/text'
import { Page } from '../shell/Page'
import { useProfile } from '../state/profile'
import { useLive, useSync } from '../state/sync'
import { headline, syncWords } from '../stories/words'
import { Badge, Button, EmptyState, Icon, Skeleton } from '../ui'
import { pendingStories, reviews, sentStories } from './api'
import { isReviewing, oldestFirst, submittedAt, writerState } from './logic'

/** The review queue for those who approve; what they sent for review for everyone else. */
export function ReviewPage() {
  const profile = useProfile()
  const [params] = useSearchParams()
  if (canReview(profile.user)) return <Queue profile={profile} />
  if (params.get('show') === 'sent' && can(profile.user, 'edit_posts')) return <Sent profile={profile} />
  return <Navigate to="../dashboard" replace />
}

/** Notes of the stories shown, fetched together. Each request also asks the service to look for new ones. */
function useNotes(list: Post[] | undefined) {
  const ids = (list ?? []).filter((p) => p.wpId > 0).map((p) => p.id)
  return useLive(
    async (signal) => new Map(await Promise.all(ids.map(async (id) => [id, await reviews.notes(id, { signal }).catch(() => [])] as const))),
    [ids],
  ).data
}

function Queue({ profile }: { profile: Profile }) {
  const { status } = useSync()
  const list = useLive((signal) => pendingStories(profile.id, { signal }), [profile.id])
  const waiting = list.data && oldestFirst(list.data.filter((p) => isReviewing(profile.user, p)))
  const notes = useNotes(waiting)
  const sendingOnly = list.data?.filter((p) => p.status === 'pending' && !isReviewing(profile.user, p) && p.authorId !== profile.user.id).length ?? 0

  return (
    <Page title="Review queue">
      <p className="mb-4 text-soft" aria-live="polite">
        {waiting ? `${waiting.length === 1 ? 'One story waits' : `${waiting.length || 'No'} stories wait`} for review, the oldest first.` : ' '}{' '}
        {status && !status.online
          ? `The site is not answering: this is the queue as of ${status.lastSyncAt ? whenUsed(status.lastSyncAt) : 'the last check'}. You can read the stories; your decisions go to the site when it answers.`
          : status?.lastSyncAt
            ? `Checked with the site ${whenUsed(status.lastSyncAt)}.`
            : ''}
      </p>
      {list.error && !list.data ? (
        <ErrorBox error={list.error} retry={list.reload} />
      ) : !waiting ? (
        <Skeleton className="h-40" />
      ) : waiting.length === 0 ? (
        <EmptyState icon="check-square-o" title="Nothing waits for review">
          When a writer submits a story for review it appears here.
          {sendingOnly > 0 && ' Some stories are still on their way to the site and appear once they are there.'}
        </EmptyState>
      ) : (
        <ul className="divide-y divide-line rounded-lg border border-line bg-surface">
          {waiting.map((p) => (
            <QueueRow key={p.id} post={p} profile={profile} notes={notes?.get(p.id)} />
          ))}
        </ul>
      )}
    </Page>
  )
}

function QueueRow({ post: p, profile, notes }: { post: Post; profile: Profile; notes: ReviewNote[] | undefined }) {
  const sync = syncWords[p.syncState]
  return (
    <li className="px-4 py-3">
      <Link to={`/p/${profile.id}/stories/${p.id}`} dir="auto" lang={langOf(p.title)} className="font-serif text-lg/7 font-semibold hover:underline">
        {headline(p.title)}
      </Link>
      <p className="mt-0.5 flex flex-wrap gap-x-4 gap-y-1 text-sm text-soft">
        <span>
          <Icon name="user-o" className="me-1" />
          <span dir="auto">{p.authorName || 'Unknown writer'}</span>
        </span>
        <span>
          <Icon name="clock-o" className="me-1" />
          Sent {siteWhen(submittedAt(p), profile)}
        </span>
        <span>{p.wordCount.toLocaleString()} words</span>
        {notes && notes.length > 0 && (
          <span>
            <Icon name="comment-o" className="me-1" />
            {notes.length === 1 ? '1 note' : `${notes.length} notes`}
          </span>
        )}
        {p.syncState !== 'synced' && (
          <span>
            <Icon name={sync.icon} className="me-1" />
            {sync.text}
          </span>
        )}
      </p>
    </li>
  )
}

const states = {
  review: { label: 'In review', tone: 'neutral', icon: 'hourglass-half' },
  returned: { label: 'Returned', tone: 'warn', icon: 'reply' },
  approved: { label: 'Approved', tone: 'ok', icon: 'check' },
} as const

/** For writers: the stories they sent for review and what became of them. */
function Sent({ profile }: { profile: Profile }) {
  const list = useLive((signal) => sentStories(profile.id, profile.user.id, { signal }), [profile.id, profile.user.id])
  const candidates = list.data?.filter((p) => p.wpId > 0)
  const notes = useNotes(candidates)
  const rows = notes && candidates?.flatMap((p) => {
    const s = writerState(profile.user, p, notes.get(p.id) ?? [])
    return s ? [{ post: p, state: s }] : []
  })

  return (
    <Page title="Sent for review">
      <p className="mb-4 text-soft">Stories you submitted for review, and what the desk decided. An editor approves them or returns them with a note.</p>
      {list.error && !list.data ? (
        <ErrorBox error={list.error} retry={list.reload} />
      ) : !rows ? (
        <Skeleton className="h-40" />
      ) : rows.length === 0 ? (
        <EmptyState icon="paper-plane-o" title="Nothing in review">
          When you submit a story for review, you can follow it here.
        </EmptyState>
      ) : (
        <ul className="divide-y divide-line rounded-lg border border-line bg-surface">
          {rows.map(({ post: p, state }) => {
            const look = states[state.kind]
            return (
              <li key={p.id} className="px-4 py-3">
                <div className="flex flex-wrap items-center gap-2">
                  <Link to={`/p/${profile.id}/stories/${p.id}`} dir="auto" lang={langOf(p.title)} className="font-serif text-lg/7 font-semibold hover:underline">
                    {headline(p.title)}
                  </Link>
                  <Badge tone={look.tone} icon={look.icon}>
                    {look.label}
                  </Badge>
                </div>
                {state.kind === 'review' ? (
                  <p className="mt-0.5 text-sm text-soft">Sent {siteWhen(submittedAt(p), profile)}</p>
                ) : (
                  <p className="mt-0.5 text-sm text-soft">
                    By <span dir="auto">{state.note.authorName || 'an editor'}</span> {siteWhen(state.note.createdAt, profile)}
                    {state.note.body && (
                      <>
                        : <q dir="auto">{state.note.body}</q>
                      </>
                    )}
                  </p>
                )}
              </li>
            )
          })}
        </ul>
      )}
    </Page>
  )
}

function ErrorBox({ error, retry }: { error: unknown; retry: () => void }) {
  return (
    <EmptyState icon="exclamation-circle" title="The stories could not be read" action={<Button onClick={retry}>Try again</Button>}>
      {errorText(error)}
    </EmptyState>
  )
}
