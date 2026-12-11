import { useCallback, useRef } from 'react'
import { useNavigate } from 'react-router'
import { errorText } from '../../api/client'
import { stories } from '../../api/stories'
import { can } from '../../lib/abilities'
import { useProfile } from '../../state/profile'
import { useToast } from '../../ui'

/** Creates an empty story on this computer and opens it. Works offline. */
export function useNewStory() {
  const profile = useProfile()
  const navigate = useNavigate()
  const toast = useToast()
  const busy = useRef(false)
  return useCallback(async () => {
    if (busy.current) return
    if (!can(profile.user, 'edit_posts')) {
      toast({ tone: 'warn', title: 'This account cannot write stories', detail: 'Ask your site administrator for access.' })
      return
    }
    busy.current = true
    try {
      const post = await stories.create(profile.id, { meta: { language: 'auto' } })
      navigate(`/p/${profile.id}/stories/${post.id}`, { state: { fresh: true } })
    } catch (err) {
      toast({ tone: 'danger', title: 'The story was not created', detail: errorText(err) })
    } finally {
      busy.current = false
    }
  }, [profile, navigate, toast])
}

export const NEW_STORY_KEYS = 'Alt+N'
