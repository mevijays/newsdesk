import { useState, type ReactNode } from 'react'
import { Link } from 'react-router'
import { media } from '../api/media'
import type { Profile, ReviewNote } from '../api/types'
import { cx } from '../lib/cx'
import { formatSite, siteWhen } from '../lib/siteTime'
import { useLive } from '../state/sync'
import { fieldsOf, type FullPost } from '../stories/fields'
import type { StorySaver } from '../stories/saver'
import { useSubmit } from '../stories/story/PublishControls'
import { useTerms } from '../stories/terms'
import { Button, Icon } from '../ui'
import { reviews } from './api'
import { Changes } from './Changes'
import { isReviewing, submittedAt, writerState, type WriterState } from './logic'
import { NoteThread } from './NoteThread'
import { ReviewDialog, reviewLabels, type ReviewAsk } from './ReviewDialog'

interface Props {
  saver: StorySaver
  post: FullPost
  profile: Profile
}

/** Above the story: the review bar for a reviewer, or the review's state for the person who sent it. */
export function StoryReview({ saver, post, profile }: Props) {
  const onSite = post.wpId > 0
  const notes = useLive(async (signal) => (onSite ? reviews.notes(post.id, { signal }) : []), [post.id, onSite])
  if (post.status === 'trash' || !onSite) return null
  if (isReviewing(profile.user, post)) return <ReviewBar saver={saver} post={post} profile={profile} notes={notes.data} onNotes={notes.reload} />
  const state = writerState(profile.user, post, notes.data ?? [])
  if (!state) return null
  return <ReviewState state={state} saver={saver} post={post} profile={profile} notes={notes.data} onNotes={notes.reload} />
}

interface BarProps extends Props {
  notes: ReviewNote[] | undefined
  onNotes: () => void
}

/** What a reviewer needs: who sent it, what changed, the notes, and the three decisions. */
function ReviewBar({ saver, post, profile, notes, onNotes }: BarProps) {
  const [ask, setAsk] = useState<ReviewAsk | null>(null)
  const categories = useTerms('category')
  const featured =
    useLive(async (signal) => (post.featuredMediaId ? media.get(post.featuredMediaId, { signal }).catch(() => null) : null), [post.featuredMediaId]).data ?? null
  const now = saver.currentText()
  const locked = post.syncState === 'conflict'

  return (
    <section aria-labelledby="review-bar" className="mb-4 rounded-lg border border-accent/40 bg-surface p-4 sm:p-5">
      <h2 id="review-bar" className="font-serif text-lg/7 font-bold">
        <Icon name="check-square-o" className="me-1.5 text-accent" />
        Waiting for your review
      </h2>
      <p className="mt-1 text-soft">
        Sent by <span dir="auto">{post.authorName || 'a writer'}</span> {siteWhen(submittedAt(post), profile)}, {post.wordCount.toLocaleString()} words.
        Changes you make here are sent with your decision.
      </p>
      <div className="mt-3 flex flex-wrap gap-2">
        {(['publish', 'schedule', 'return'] as const).map((a) => (
          <Button
            key={a}
            variant={a === 'publish' ? 'primary' : 'secondary'}
            disabled={locked}
            title={locked ? 'Settle the changes on both sides first' : undefined}
            onClick={() => setAsk(a)}
          >
            {reviewLabels[a]}
          </Button>
        ))}
      </div>

      <details open className="group mt-5">
        <summary className="cursor-pointer rounded-sm font-semibold">What changed</summary>
        <div className="mt-3">
          <Changes post={post} profile={profile} now={now} notes={notes ?? []} />
        </div>
      </details>

      <div className="mt-5 border-t border-line pt-4">
        <NoteThread post={post} profile={profile} notes={notes} reader={post.authorName || 'The writer'} onAdded={onNotes} />
      </div>

      {ask && (
        <ReviewDialog
          ask={ask}
          saver={saver}
          post={post}
          profile={profile}
          fields={fieldsOf({ ...post, content: now.content, title: now.title })}
          categories={categories}
          featured={featured}
          onClose={() => setAsk(null)}
        />
      )}
    </section>
  )
}

interface StateProps extends BarProps {
  state: NonNullable<WriterState>
}

/** In review, returned with a note, or approved: for the person who sent the story. */
function ReviewState({ state, saver, post, profile, notes, onNotes }: StateProps) {
  const submit = useSubmit(saver)
  const [busy, setBusy] = useState(false)
  const [open, setOpen] = useState(state.kind === 'returned')
  const count = notes?.length ?? 0
  const byMe = state.kind !== 'review' && state.note.authorId === profile.user.id
  const who = state.kind === 'review' ? '' : byMe ? 'You' : state.note.authorName || 'An editor'

  const again = async () => {
    setBusy(true)
    await submit({ status: 'pending', label: 'Submit for review' })
    setBusy(false)
  }

  let tone = 'bg-sunken'
  let icon = 'hourglass-half'
  let title: ReactNode
  let body: ReactNode = null
  switch (state.kind) {
    case 'review':
      title = 'In review'
      body = post.authorId === profile.user.id ? 'An editor will approve it or send it back with a note. You can still change it and press Update.' : 'It waits for an editor.'
      break
    case 'returned':
      tone = 'bg-warn-wash'
      icon = 'reply'
      title = byMe ? (
        <>
          You returned this story to <span dir="auto">{post.authorName || 'the writer'}</span>
        </>
      ) : (
        <>
          Returned by <span dir="auto">{who}</span>
        </>
      )
      body = byMe ? (
        <Link to={`/p/${profile.id}/review`} className="text-accent underline underline-offset-3">
          Back to the review queue
        </Link>
      ) : (
        'Edit the story and submit it again when it is ready.'
      )
      break
    case 'approved':
      tone = 'bg-ok-wash'
      icon = 'check'
      title = (
        <>
          {byMe ? 'You approved this story' : <>Approved by <span dir="auto">{who}</span></>}
          {post.status === 'future' && post.scheduledAt ? `; it goes live ${formatSite(post.scheduledAt, profile, 'full')}` : ''}
        </>
      )
      break
  }

  return (
    <section aria-label="Review" className={cx('mb-4 rounded-lg p-4', tone)}>
      <p className="font-semibold">
        <Icon name={icon} className="me-1.5" />
        {title}
        {state.kind !== 'review' && state.note.body && (
          <>
            :{' '}
            <q dir="auto" className="font-normal">
              {state.note.body}
            </q>
          </>
        )}
      </p>
      {body && <p className="mt-1">{body}</p>}
      <div className="mt-3 flex flex-wrap gap-2">
        {state.kind === 'returned' && !byMe && (
          <Button size="sm" variant="primary" busy={busy} onClick={again}>
            Submit again for review
          </Button>
        )}
        <Button size="sm" variant="ghost" aria-expanded={open} onClick={() => setOpen(!open)}>
          <Icon name={open ? 'angle-up' : 'angle-down'} /> {open ? 'Hide notes' : count ? `Notes (${count})` : 'Notes'}
        </Button>
      </div>
      {open && (
        <div className="mt-3 rounded-md bg-surface p-3">
          <NoteThread post={post} profile={profile} notes={notes} reader="The desk" onAdded={onNotes} />
        </div>
      )}
    </section>
  )
}
