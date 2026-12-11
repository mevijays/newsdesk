import { useSyncExternalStore } from 'react'
import { Link, useParams } from 'react-router'
import { allSavers, subscribeSavers } from '../stories/registry'
import { headline } from '../stories/words'
import { Icon } from '../ui'

/** Stories whose screen is closed but whose text is not stored yet. NewsDesk keeps trying meanwhile. */
export function UnsavedNotice() {
  const { profileId = '', storyId } = useParams()
  const savers = useSyncExternalStore(subscribeSavers, allSavers)
  const waiting = savers.filter((s) => {
    const { post, save } = s.getView()
    return post.profileId === profileId && post.id !== storyId && !s.attached && (save.kind === 'failed' || save.kind === 'clash')
  })
  if (!waiting.length) return null
  return (
    <div role="alert" className="bg-danger-wash px-4 py-3 sm:px-8">
      <p>
        <Icon name="exclamation-circle" className="me-1 text-danger" />
        <strong>Not saved yet:</strong>{' '}
        {waiting.map((s, i) => {
          const { post, fields } = s.getView()
          return (
            <span key={post.id}>
              {i > 0 && ', '}
              <Link to={`/p/${profileId}/stories/${post.id}`} dir="auto" className="underline underline-offset-3">
                {headline(fields.title)}
              </Link>
            </span>
          )
        })}
        . The text is kept in this browser and NewsDesk keeps trying.
      </p>
    </div>
  )
}
