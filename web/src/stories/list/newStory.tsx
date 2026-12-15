import { createContext, use, useCallback, useRef, useState, type ReactNode } from 'react'
import { useNavigate } from 'react-router'
import { errorText } from '../../api/client'
import { stories } from '../../api/stories'
import type { PostFields } from '../../api/types'
import { can } from '../../lib/abilities'
import { useProfile } from '../../state/profile'
import { useToast } from '../../ui'
import { TemplateDialog, type TemplatePick } from '../templates/TemplatePicker'

/** Creates a story on this computer and opens it. Works offline. */
function useCreate() {
  const profile = useProfile()
  const navigate = useNavigate()
  const toast = useToast()
  const busy = useRef(false)
  return useCallback(
    async (fields: Partial<PostFields>) => {
      if (busy.current) return false
      busy.current = true
      try {
        const post = await stories.create(profile.id, fields)
        navigate(`/p/${profile.id}/stories/${post.id}`, { state: { fresh: true } })
        return true
      } catch (err) {
        toast({ tone: 'danger', title: 'The story was not created', detail: errorText(err) })
        return false
      } finally {
        busy.current = false
      }
    },
    [profile, navigate, toast],
  )
}

const NewStoryContext = createContext<(() => void) | null>(null)

/** Holds the "New story" dialog, a choice of Blank or a template, for every screen of a profile. */
export function NewStoryProvider({ children }: { children: ReactNode }) {
  const profile = useProfile()
  const toast = useToast()
  const create = useCreate()
  const [open, setOpen] = useState(false)
  const [busy, setBusy] = useState(false)
  const start = useCallback(() => {
    if (!can(profile.user, 'edit_posts')) {
      toast({ tone: 'warn', title: 'This account cannot write stories', detail: 'Ask your site administrator for access.' })
      return
    }
    setOpen(true)
  }, [profile, toast])
  const choose = async (pick: TemplatePick) => {
    setBusy(true)
    const ok = await create(pick.kind === 'blank' ? { meta: { language: 'auto' } } : { content: pick.content, meta: { language: pick.language } })
    setBusy(false)
    if (ok) setOpen(false)
  }
  return (
    <NewStoryContext value={start}>
      {children}
      {open && <TemplateDialog title="New story" confirmLabel="Start writing" blank busy={busy} onClose={() => setOpen(false)} onChoose={choose} />}
    </NewStoryContext>
  )
}

/** Opens the new story dialog. Outside a profile's screens, makes a blank story at once. */
export function useNewStory() {
  const open = use(NewStoryContext)
  const create = useCreate()
  const profile = useProfile()
  const toast = useToast()
  return useCallback(() => {
    if (open) return open()
    if (!can(profile.user, 'edit_posts')) {
      toast({ tone: 'warn', title: 'This account cannot write stories', detail: 'Ask your site administrator for access.' })
      return
    }
    void create({ meta: { language: 'auto' } })
  }, [open, create, profile, toast])
}

export const NEW_STORY_KEYS = 'Alt+N'
