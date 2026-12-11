import { useEffect, useState } from 'react'
import { Link, useParams } from 'react-router'
import { ApiError, APP_STOPPED, errorText } from '../../api/client'
import { stories } from '../../api/stories'
import { LockNotice } from '../../companion/LockNotice'
import { useEditLock } from '../../companion/useEditLock'
import { Page } from '../../shell/Page'
import { useProfile } from '../../state/profile'
import { Button, EmptyState, Skeleton } from '../../ui'
import { openSaver, saverFor, watchPage } from '../registry'
import type { StorySaver } from '../saver'
import { StoryWorkspace } from './StoryWorkspace'

watchPage()

/** Opens a story: from a screen that is still saving it, or from the service. */
export default function StoryScreen() {
  const { storyId = '' } = useParams()
  const profile = useProfile()
  const [saver, setSaver] = useState<StorySaver | null>(() => openSaver(storyId) ?? null)
  const [error, setError] = useState<unknown>(null)
  const [round, setRound] = useState(0)
  const lock = useEditLock(storyId, profile)

  useEffect(() => {
    const open = openSaver(storyId)
    if (open) return setSaver(open)
    setSaver(null)
    setError(null)
    const ctl = new AbortController()
    stories.get(storyId, { signal: ctl.signal }).then(
      (post) => !ctl.signal.aborted && setSaver(saverFor(post)),
      (err) => !ctl.signal.aborted && setError(err),
    )
    return () => ctl.abort()
  }, [storyId, round])

  const back = `/p/${profile.id}/stories`
  if (error)
    return (
      <Page title="Story">
        {error instanceof ApiError && error.code === 'not_found' ? (
          <EmptyState icon="file-o" title="This story is not on this computer" action={<Link to={back}>Back to stories</Link>}>
            It may have been deleted here. Stories that are only on the site can be found with “Find on site” in the story list.
          </EmptyState>
        ) : (
          <EmptyState icon="plug" title="The story did not open" action={<Button onClick={() => setRound(round + 1)}>Try again</Button>}>
            {error instanceof ApiError && error.code === APP_STOPPED ? 'NewsDesk is not answering. Open it again from your applications, then try again.' : errorText(error)}
          </EmptyState>
        )}
      </Page>
    )
  if (!saver || saver.getView().post.id !== storyId)
    return (
      <div aria-busy="true">
        <p role="status" className="sr-only">
          Opening the story
        </p>
        <Skeleton className="mb-6 h-12 w-2/3" />
        <Skeleton className="h-96" />
      </div>
    )
  return (
    <>
      <LockNotice lock={lock} />
      <StoryWorkspace key={saver.rescueKey} saver={saver} />
    </>
  )
}
