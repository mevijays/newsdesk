import { useState } from 'react'
import { useNavigate } from 'react-router'
import { errorText } from '../../api/client'
import { stories, sync } from '../../api/stories'
import type { Profile } from '../../api/types'
import { useOnline } from '../../lib/hooks'
import { siteWhen } from '../../lib/siteTime'
import { useLive, useSync } from '../../state/sync'
import { Button, Icon, IssueCard, useToast } from '../../ui'
import type { FullPost } from '../fields'
import { actionLabels, issueActions, type IssueAction } from '../issues'
import type { SendStatus } from '../publishing'
import type { StorySaver } from '../saver'
import { StoryReview } from '../../review/StoryReview'
import { useSubmit } from './PublishControls'

const pressed: Record<SendStatus, string> = {
  publish: 'Publish',
  future: 'Schedule',
  pending: 'Submit for review',
  draft: 'Save as draft',
  private: 'Publish privately',
}

type BannerProps = { saver: StorySaver; post: FullPost; profile: Profile }

/** After a submit: what happens next and a way back; and the story's review. */
export function QueueBanner(props: BannerProps) {
  return (
    <>
      <SendBanner {...props} />
      <StoryReview {...props} />
    </>
  )
}

function SendBanner({ saver, post, profile }: BannerProps) {
  const online = useOnline()
  const { status } = useSync()
  const toast = useToast()
  const submit = useSubmit(saver)
  const [busy, setBusy] = useState(false)
  const queued = post.syncState === 'queued'
  const outbox = useLive(async (signal) => (queued ? sync.outbox(profile.id, { signal }) : []), [profile.id, queued, post.revision])
  const entry = outbox.data?.find((e) => e.postId === post.id)
  if (!queued || post.status === 'trash') return null

  const running = entry?.state === 'running'
  const edited = saver.unsaved || (!!entry && Date.parse(post.updatedAt) > Date.parse(entry.createdAt))
  const reachable = online && status?.online !== false
  const label = pressed[post.status as SendStatus] ?? 'Send'

  const takeBack = async () => {
    setBusy(true)
    try {
      await saver.act((p) => stories.cancel(p.id), false)
      toast({ title: 'Taken back', detail: 'Nothing was sent. The story stays on this computer.' })
    } catch (err) {
      toast({ tone: 'danger', title: 'It could not be taken back', detail: errorText(err) })
    }
    setBusy(false)
  }

  return (
    <div role="status" className="mb-4 rounded-lg bg-accent-wash p-4">
      <p className="font-semibold">
        <Icon name={running ? 'paper-plane' : 'clock-o'} className="me-1 text-accent" />
        {running ? 'Being sent now.' : 'Waiting to be sent.'}{' '}
        <span className="font-normal">
          {!reachable
            ? 'You are offline; it will go out when the site answers.'
            : entry?.lastError
              ? `${entry.lastError} Next try ${siteWhen(entry.nextAttemptAt, profile)}.`
              : 'It goes out in a moment.'}
        </span>
      </p>
      {edited && <p className="mt-1">Changes since you pressed {label} are not included.</p>}
      <div className="mt-3 flex flex-wrap gap-2">
        {edited && (
          <Button size="sm" variant="primary" onClick={() => submit({ status: post.status as SendStatus, label }, post.scheduledAt)}>
            Include my changes
          </Button>
        )}
        {!running && (
          <Button size="sm" busy={busy} onClick={takeBack}>
            Take back
          </Button>
        )}
      </div>
    </div>
  )
}

interface IssueProps {
  saver: StorySaver
  post: FullPost
  profile: Profile
  onPublishNow: () => void
  onNewTime: () => void
  onImages: () => void
}

/** A problem with sending, in the writer's words, with what can be done about it. */
export function IssueBanner({ saver, post, profile, onPublishNow, onNewTime, onImages }: IssueProps) {
  const navigate = useNavigate()
  const toast = useToast()
  const submit = useSubmit(saver)
  const [busy, setBusy] = useState<IssueAction | null>(null)
  const issue = post.syncIssue
  if (!issue || post.syncState === 'queued') return null

  const handlers: Record<IssueAction, () => Promise<unknown> | void> = {
    publishNow: onPublishNow,
    newTime: onNewTime,
    images: onImages,
    compare: () => navigate(`/p/${profile.id}/stories/${post.id}/compare`),
    review: () => submit({ status: 'pending', label: 'Submit for review' }),
    retry: () => saver.act((p) => stories.retry(p.id), true),
    trash: () => saver.act((p) => stories.trash(p.id), true),
    duplicate: async () => {
      await saver.save()
      const copy = await stories.duplicate(post.id)
      toast({ title: 'Kept as a new draft', detail: 'This is the copy. It is only on this computer for now.' })
      navigate(`/p/${profile.id}/stories/${copy.id}`)
    },
  }
  const run = async (a: IssueAction) => {
    setBusy(a)
    try {
      await handlers[a]()
    } catch (err) {
      toast({ tone: 'danger', title: 'That did not work', detail: errorText(err) })
    }
    setBusy(null)
  }

  return (
    <div className="mb-4">
      <IssueCard issue={issue}>
        <div className="mt-3 flex flex-wrap gap-2">
          {issueActions(issue).map((a, i) => (
            <Button key={a} size="sm" variant={i === 0 ? 'primary' : 'secondary'} busy={busy === a} onClick={() => run(a)}>
              {actionLabels[a]}
            </Button>
          ))}
        </div>
      </IssueCard>
    </div>
  )
}
