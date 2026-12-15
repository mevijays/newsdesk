import { memo, useState } from 'react'
import { Link, useNavigate } from 'react-router'
import { errorText } from '../../api/client'
import { stories } from '../../api/stories'
import type { Post, Profile } from '../../api/types'
import { siteWhen } from '../../lib/siteTime'
import { langOf } from '../../lib/text'
import { Badge, Button, Dialog, Icon, Menu, useToast, type MenuItem } from '../../ui'
import { canTrashStory } from '../publishing'
import { headline, needsAttention, statusText, statusTone, syncWords } from '../words'

export function storyTime(p: Post, profile: Profile): string {
  if (p.status === 'future' && p.scheduledAt) return `Goes out ${siteWhen(p.scheduledAt, profile)}`
  if (p.status === 'publish' && p.remoteStatus === 'publish' && p.publishedAt) return `Published ${siteWhen(p.publishedAt, profile)}`
  return `Changed ${siteWhen(p.updatedAt, profile)}`
}

interface Props {
  post: Post
  profile: Profile
  onChanged: () => void
}

export const StoryRow = memo(function StoryRow({ post: p, profile, onChanged }: Props) {
  const navigate = useNavigate()
  const toast = useToast()
  const [deleting, setDeleting] = useState(false)
  const base = `/p/${profile.id}/stories`
  const sync = syncWords[p.syncState]

  const run = (work: () => Promise<unknown>, done: string) => async () => {
    try {
      await work()
      toast({ title: done })
      onChanged()
    } catch (err) {
      toast({ tone: 'danger', title: 'That did not work', detail: errorText(err) })
    }
  }

  const items: MenuItem[] = [{ label: 'Open', icon: 'pencil', onSelect: () => navigate(`${base}/${p.id}`) }]
  if (p.syncState === 'conflict') items.push({ label: 'Compare versions', icon: 'columns', onSelect: () => navigate(`${base}/${p.id}/compare`) })
  if (p.syncState === 'queued') items.push({ label: 'Take back', icon: 'undo', onSelect: run(() => stories.cancel(p.id), 'Taken back. It stays on this computer.') })
  if (p.syncState === 'error') items.push({ label: 'Try sending again', icon: 'repeat', onSelect: run(() => stories.retry(p.id), 'Sending again') })
  if (p.status !== 'trash') {
    items.push({
      label: 'Duplicate',
      icon: 'files-o',
      onSelect: async () => {
        try {
          const copy = await stories.duplicate(p.id)
          navigate(`${base}/${copy.id}`)
        } catch (err) {
          toast({ tone: 'danger', title: 'The copy was not made', detail: errorText(err) })
        }
      },
    })
    if (canTrashStory(profile.user, p))
      items.push({
        label: 'Move to trash',
        icon: 'trash-o',
        divider: true,
        onSelect: run(() => stories.trash(p.id), p.wpId ? 'Moved to the trash, here and on the site' : 'Moved to the trash'),
      })
  } else {
    items.push({ label: 'Restore as draft', icon: 'undo', onSelect: run(() => stories.restore(p.id), 'Restored as a draft') })
    if (p.syncState !== 'queued') items.push({ label: 'Delete from this computer…', icon: 'times', divider: true, onSelect: () => setDeleting(true) })
  }

  return (
    <li className="grid grid-cols-[1fr_auto] items-start gap-x-4 gap-y-1 border-b border-line px-1 py-3.5 sm:grid-cols-[1fr_9rem_11rem_auto]">
      <div className="col-start-1 row-span-2 row-start-1 min-w-0 sm:row-span-1">
        <Link to={`${base}/${p.id}`} dir="auto" lang={langOf(p.title)} className="font-serif text-lg/7 font-semibold hover:underline">
          {headline(p.title)}
        </Link>
        <p className="mt-0.5 flex flex-wrap items-center gap-x-3 gap-y-0.5 text-sm text-soft">
          <span dir="auto">{p.authorName || 'You'}</span>
          <span>{p.wordCount.toLocaleString()} words</span>
          <span className={needsAttention(p) ? 'font-semibold text-danger' : p.syncState === 'queued' ? 'text-warn' : undefined}>
            <Icon name={sync.icon} /> {p.syncIssue && needsAttention(p) ? p.syncIssue.title : sync.text}
          </span>
          <span className="sm:hidden">{storyTime(p, profile)}</span>
        </p>
      </div>
      <div className="col-start-2 row-start-1 justify-self-end sm:col-auto sm:row-auto sm:justify-self-start sm:pt-1">
        <Badge tone={statusTone(p.status)}>{statusText(p)}</Badge>
      </div>
      <p className="hidden pt-1 text-sm text-soft sm:block">{storyTime(p, profile)}</p>
      <Menu
        align="end"
        className="col-start-2 row-start-2 justify-self-end sm:col-auto sm:row-auto"
        trigger={(props) => (
          <button {...props} aria-label={`Actions for ${headline(p.title)}`} className="inline-grid size-10 place-items-center rounded-md text-soft hover:bg-sunken">
            <Icon name="ellipsis-h" className="text-lg" />
          </button>
        )}
        items={items}
      />
      {deleting && (
        <Dialog
          title="Delete this story for good?"
          onClose={() => setDeleting(false)}
          footer={
            <>
              <Button onClick={() => setDeleting(false)}>Keep it</Button>
              <Button variant="danger" data-autofocus onClick={run(() => stories.remove(p.id), 'Deleted from this computer')}>
                Delete for good
              </Button>
            </>
          }
        >
          <p>
            <strong dir="auto" lang={langOf(p.title)}>{headline(p.title)}</strong> and its history are removed from this computer. You cannot undo this.
          </p>
          {p.wpId > 0 && <p className="mt-2 text-soft">The copy in the site’s trash stays there.</p>}
        </Dialog>
      )}
    </li>
  )
})
