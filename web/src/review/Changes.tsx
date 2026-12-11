import { useEffect, useId, useState } from 'react'
import { ApiError, errorText } from '../api/client'
import type { Post, Profile, RemoteRevision, ReviewNote } from '../api/types'
import { plainText } from '../editor/text'
import { siteWhen } from '../lib/siteTime'
import { SideBySide } from '../stories/compare/SideBySide'
import { headline } from '../stories/words'
import { Button, Icon, Select, Skeleton } from '../ui'
import { reviews } from './api'
import { defaultBase, personName } from './logic'

interface Props {
  post: Post
  profile: Profile
  /** The story as it is on screen now. */
  now: { title: string; content: string }
  notes: ReviewNote[]
}

const NONE = 0

/** What changed: one of the site's earlier versions beside the text now, word by word. */
export function Changes({ post, profile, now, notes }: Props) {
  const [state, setState] = useState<{ revisions?: RemoteRevision[]; error?: unknown }>({})
  const [round, setRound] = useState(0)
  const [picked, setPicked] = useState<number | null>(null)
  const selectId = useId()

  // Read again only when the site's copy changes: every request goes to the site.
  useEffect(() => {
    const ctl = new AbortController()
    reviews.revisions(post.id, { signal: ctl.signal }).then(
      (revisions) => !ctl.signal.aborted && setState({ revisions }),
      (error) => !ctl.signal.aborted && setState({ error }),
    )
    return () => ctl.abort()
  }, [post.id, post.remoteModified, round])

  if (state.error) {
    const offline = state.error instanceof ApiError && state.error.code === 'offline'
    return (
      <div className="rounded-md bg-sunken p-3 text-soft">
        <p>
          <Icon name={offline ? 'wifi' : 'exclamation-circle'} className="me-1" />
          {offline
            ? 'The site’s earlier versions need a connection to the site. You can still read the story and decide.'
            : `The earlier versions could not be read. ${errorText(state.error)}`}
        </p>
        <Button size="sm" className="mt-2" onClick={() => setRound(round + 1)}>
          Try again
        </Button>
      </div>
    )
  }
  const revisions = state.revisions
  if (!revisions) return <Skeleton className="h-40" />
  if (!revisions.length) return <p className="text-soft">The site has no earlier versions of this story.</p>

  const baseId = picked ?? defaultBase(revisions, notes) ?? NONE
  const base = revisions.find((r) => r.id === baseId)
  const name = (r: RemoteRevision) => personName(r.authorId, profile.user, post, notes)
  const label = (r: RemoteRevision) => `${siteWhen(r.date, profile)}, by ${name(r)}`

  return (
    <div>
      <div className="mb-3 max-w-md">
        <label htmlFor={selectId} className="mb-1.5 block font-semibold">
          Compare with
        </label>
        <Select id={selectId} value={baseId} onChange={(e) => setPicked(Number(e.target.value))}>
          <option value={NONE}>Nothing: show the story as it is now</option>
          {revisions.map((r, i) => (
            <option key={r.id} value={r.id}>
              {i === 0 ? `The site’s latest version (${label(r)})` : `The version of ${label(r)}`}
            </option>
          ))}
        </Select>
      </div>
      {!base ? (
        <>
          <p className="mb-3 text-sm text-soft">Every version on the site is by {name(revisions[0]!)}. Choose one above to see what changed.</p>
          <div dir="auto" className="rounded-lg border border-line bg-surface p-4 font-serif text-base/7 whitespace-pre-wrap wrap-anywhere">
            {plainText(now.content) || <span className="text-faint">Empty</span>}
          </div>
        </>
      ) : (
        <>
          {base.title.trim() !== now.title.trim() && (
            <p className="mb-3">
              <span className="font-semibold">Headline changed.</span> It was:{' '}
              <q dir="auto" className="font-serif">
                {headline(base.title)}
              </q>
            </p>
          )}
          <SideBySide left={{ label: `Then: ${label(base)}`, text: plainText(base.content) }} right={{ label: 'Now', text: plainText(now.content) }} />
        </>
      )}
    </div>
  )
}
