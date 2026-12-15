import { useState } from 'react'
import { errorText } from '../../api/client'
import { stories } from '../../api/stories'
import type { Media, Profile, Term } from '../../api/types'
import { isReviewing } from '../../review/logic'
import { ReviewDialog, reviewLabels, type ReviewAsk } from '../../review/ReviewDialog'
import { Button, Dialog, Icon, Menu, useToast } from '../../ui'
import type { Fields, FullPost } from '../fields'
import { moves, type Move } from '../publishing'
import type { StorySaver } from '../saver'
import { PublishDialog } from './PublishDialog'

export interface PublishProps {
  saver: StorySaver
  post: FullPost
  fields: Fields
  profile: Profile
  categories: Term[]
  featured: Media | null
}

/** Sends the story at its present revision, after saving what was typed. */
export function useSubmit(saver: StorySaver) {
  const toast = useToast()
  return async (move: Pick<Move, 'status' | 'label'>, scheduledAt: string | null = null) => {
    try {
      const post = await saver.act((p) => stories.submit(p.id, { revision: p.revision, status: move.status, scheduledAt }), true)
      toast({
        title: post.syncState === 'queued' ? 'Waiting to be sent' : 'Done',
        detail: 'It goes out as soon as the site answers. You can keep working.',
      })
      return true
    } catch (err) {
      const unsaved = err instanceof Error && err.message === 'not saved'
      toast({
        tone: 'danger',
        title: unsaved ? 'Nothing was sent: your latest changes are not saved yet' : 'The story was not sent',
        detail: unsaved ? 'Try again when the save works.' : errorText(err),
      })
      return false
    }
  }
}

/** The main publishing button that fits the story and the account, and a menu with the other choices. */
export function PublishControls(props: PublishProps) {
  return isReviewing(props.profile.user, props.post) ? <ReviewControls {...props} /> : <SendControls {...props} />
}

/** For a story waiting for this account's review: approve, schedule, return, or keep it waiting with changes. */
function ReviewControls({ saver, post, fields, profile, categories, featured }: PublishProps) {
  const submit = useSubmit(saver)
  const [ask, setAsk] = useState<ReviewAsk | null>(null)
  const locked = post.syncState === 'conflict'
  return (
    <div className="flex">
      <Button
        variant="primary"
        disabled={locked}
        title={locked ? 'Settle the changes on both sides first' : undefined}
        onClick={() => setAsk('publish')}
        className="rounded-e-none"
      >
        {reviewLabels.publish}
      </Button>
      <Menu
        align="end"
        trigger={(p) => (
          <button
            {...p}
            disabled={locked}
            aria-label="More review choices"
            className="inline-grid min-h-10 w-9 place-items-center rounded-e-md border-s border-on-accent/30 bg-accent text-on-accent hover:bg-accent-strong disabled:opacity-55"
          >
            <Icon name="angle-down" />
          </button>
        )}
        items={[
          { label: reviewLabels.schedule, onSelect: () => setAsk('schedule') },
          { label: reviewLabels.return, onSelect: () => setAsk('return') },
          { label: 'Save my changes, keep it in review', divider: true, onSelect: () => void submit({ status: 'pending', label: 'Update' }) },
        ]}
      />
      {ask && (
        <ReviewDialog
          ask={ask}
          saver={saver}
          post={post}
          profile={profile}
          fields={{ ...fields, content: saver.currentText().content }}
          categories={categories}
          featured={featured}
          onClose={() => setAsk(null)}
        />
      )}
    </div>
  )
}

function SendControls({ saver, post, fields, profile, categories, featured }: PublishProps) {
  const submit = useSubmit(saver)
  const [asking, setAsking] = useState<Move | null>(null)
  const [busy, setBusy] = useState(false)
  const { main, more } = moves(profile.user, post, post.status === 'future' && post.remoteStatus !== 'future')
  const locked = post.syncState === 'conflict'
  const nothingNew = post.syncState === 'synced' && !saver.unsaved && main?.id === 'update'

  const choose = async (move: Move) => {
    // Submitting for review gets the same last look and checklist as publishing.
    if (move.pickTime || move.goesLive || move.takesDown || move.id === 'pending') return setAsking(move)
    setBusy(true)
    await submit(move, move.status === 'future' ? post.scheduledAt : null)
    setBusy(false)
  }

  if (!main) return null
  return (
    <div className="flex">
      <Button
        variant="primary"
        busy={busy}
        disabled={locked || nothingNew}
        title={nothingNew ? 'The site already has this version' : locked ? 'Settle the changes on both sides first' : undefined}
        onClick={() => choose(main)}
        className={more.length ? 'rounded-e-none' : undefined}
      >
        {main.label}
      </Button>
      {more.length > 0 && (
        <Menu
          align="end"
          trigger={(props) => (
            <button
              {...props}
              disabled={locked}
              aria-label="More ways to publish"
              className="inline-grid min-h-10 w-9 place-items-center rounded-e-md border-s border-on-accent/30 bg-accent text-on-accent hover:bg-accent-strong disabled:opacity-55"
            >
              <Icon name="angle-down" />
            </button>
          )}
          items={more.map((m) => ({ label: m.label, onSelect: () => void choose(m) }))}
        />
      )}
      {asking && (asking.takesDown ? (
        <Dialog
          title="Take this story off the site?"
          onClose={() => setAsking(null)}
          footer={
            <>
              <Button onClick={() => setAsking(null)}>Keep it live</Button>
              <Button variant="danger" data-autofocus onClick={async () => (await submit(asking)) && setAsking(null)}>
                {asking.label}
              </Button>
            </>
          }
        >
          <p>Readers will no longer see it. It stays on the site as a draft, and here on this computer.</p>
        </Dialog>
      ) : (
        <PublishDialog
          move={asking}
          fields={{ ...fields, content: saver.currentText().content }}
          profile={profile}
          categories={categories}
          featured={featured}
          scheduledAt={post.scheduledAt}
          onClose={() => setAsking(null)}
          onConfirm={async (at) => {
            if (await submit(asking, at)) setAsking(null)
          }}
        />
      ))}
    </div>
  )
}
