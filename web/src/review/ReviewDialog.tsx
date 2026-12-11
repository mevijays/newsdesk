import { useState } from 'react'
import { errorText } from '../api/client'
import type { Media, Profile, ReviewDecision, Term } from '../api/types'
import { formatSite } from '../lib/siteTime'
import { useSync } from '../state/sync'
import type { Fields, FullPost } from '../stories/fields'
import type { Move } from '../stories/publishing'
import type { StorySaver } from '../stories/saver'
import { PublishDialog } from '../stories/story/PublishDialog'
import { Button, Dialog, useToast } from '../ui'
import { reviews } from './api'
import { NoPluginHint, NoteBox } from './NoteThread'

export type ReviewAsk = 'publish' | 'schedule' | 'return'

export const reviewLabels: Record<ReviewAsk, string> = {
  publish: 'Approve and publish',
  schedule: 'Approve and schedule…',
  return: 'Return with note…',
}

/** Approves or returns the story at its present revision, after saving what was typed. */
export function useDecide(saver: StorySaver, profile: Profile) {
  const toast = useToast()
  const { status } = useSync()
  return async (d: Omit<ReviewDecision, 'revision'>, writer: string) => {
    try {
      const post = await saver.act((p) => reviews.decide(p.id, { ...d, revision: p.revision }), true)
      const waiting = post.syncState === 'queued' && status && !status.online ? ' It goes to the site as soon as the site answers.' : ''
      toast(
        !d.approve
          ? {
              title: `Returned to ${writer}`,
              detail: profile.hasCompanion
                ? `The story goes back as a draft, with your note.${waiting}`
                : `The story goes back as a draft. Your note stays on this computer: the site has no NewsDesk plugin.${waiting}`,
            }
          : d.status === 'future' && d.scheduledAt
            ? { title: 'Approved and scheduled', detail: `It goes live ${formatSite(d.scheduledAt, profile, 'full')}.${waiting}` }
            : { title: 'Approved', detail: `It goes live as soon as the site has it.${waiting}` },
      )
      return true
    } catch (err) {
      const unsaved = err instanceof Error && err.message === 'not saved'
      toast({
        tone: 'danger',
        title: unsaved ? 'Nothing was decided: your latest changes are not saved yet' : 'Nothing was decided',
        detail: unsaved ? 'Try again when the save works.' : errorText(err),
      })
      return false
    }
  }
}

interface Props {
  ask: ReviewAsk
  saver: StorySaver
  post: FullPost
  profile: Profile
  fields: Fields
  categories: Term[]
  featured: Media | null
  onClose: () => void
}

const approveMoves: Record<'publish' | 'schedule', Move> = {
  publish: { id: 'approve', label: 'Approve and publish', status: 'publish', goesLive: true },
  schedule: { id: 'approve-schedule', label: 'Approve and schedule', status: 'future', pickTime: true, goesLive: true },
}

/** Asks for what an approval or return needs: a time, a note, a last look. */
export function ReviewDialog({ ask, saver, post, profile, fields, categories, featured, onClose }: Props) {
  const [note, setNote] = useState('')
  const [busy, setBusy] = useState(false)
  const decide = useDecide(saver, profile)
  const writer = post.authorName || 'the writer'

  if (ask === 'return') {
    const send = async () => {
      if (!note.trim() || busy) return
      setBusy(true)
      if (await decide({ approve: false, note: note.trim() }, writer)) onClose()
      else setBusy(false)
    }
    return (
      <Dialog
        title="Return to the writer"
        onClose={onClose}
        footer={
          <>
            <Button onClick={onClose}>Not yet</Button>
            <Button variant="primary" busy={busy} disabled={!note.trim()} onClick={send}>
              Return with note
            </Button>
          </>
        }
      >
        <p className="mb-4 text-soft">
          <span dir="auto">{writer}</span> gets the story back as a draft, to change it and submit it again.
        </p>
        <NoteBox label="What should change?" value={note} onChange={setNote} onSubmit={send} required autoFocus />
        {!profile.hasCompanion && <NoPluginHint reader={writer === 'the writer' ? 'The writer' : writer} className="mt-3" />}
      </Dialog>
    )
  }

  const move = approveMoves[ask]
  return (
    <PublishDialog
      move={move}
      title={ask === 'schedule' ? 'Approve and schedule' : 'Approve and publish?'}
      confirmLabel={ask === 'schedule' ? 'Approve and schedule' : 'Approve and publish'}
      fields={fields}
      profile={profile}
      categories={categories}
      featured={featured}
      scheduledAt={post.scheduledAt}
      onClose={onClose}
      onConfirm={async (at) => {
        if (await decide({ approve: true, status: move.status as 'publish' | 'future', scheduledAt: at, note: note.trim() }, writer)) onClose()
      }}
    >
      <div className="mt-5">
        <NoteBox label="Note for the writer (optional)" value={note} onChange={setNote} />
        {!profile.hasCompanion && note.trim() && <NoPluginHint reader={writer} className="mt-2" />}
      </div>
    </PublishDialog>
  )
}
