import { useId, useState, type KeyboardEvent } from 'react'
import { errorText } from '../api/client'
import type { Post, Profile, ReviewNote } from '../api/types'
import { cx } from '../lib/cx'
import { siteWhen } from '../lib/siteTime'
import { Badge, Button, Icon, useToast } from '../ui'
import { MAX_NOTE, reviews } from './api'
import { noteDelivery } from './logic'

const isMac = typeof navigator !== 'undefined' && /Mac|iPhone|iPad/.test(navigator.platform)

const kinds: Record<ReviewNote['kind'], { label: string; tone: 'neutral' | 'ok' | 'warn' } | null> = {
  note: null,
  returned: { label: 'Returned', tone: 'warn' },
  approved: { label: 'Approved', tone: 'ok' },
}

/** Says plainly who will not see a note when the site lacks the NewsDesk plugin. */
export function NoPluginHint({ reader, className }: { reader: string; className?: string }) {
  return (
    <p className={cx('text-sm text-soft', className)}>
      <Icon name="info-circle" className="me-1" />
      This site does not have the NewsDesk plugin, so notes stay on this computer. {reader} will not see them unless the NewsDesk plugin is
      added to the site. Changes of status still reach the site.
    </p>
  )
}

/** A multi-line text box that looks like the app's other fields. */
export function NoteBox(props: {
  label: string
  value: string
  onChange: (v: string) => void
  onSubmit?: () => void
  required?: boolean
  autoFocus?: boolean
  hint?: string
}) {
  const id = useId()
  const left = MAX_NOTE - props.value.length
  const keys = (e: KeyboardEvent) => {
    if (e.key === 'Enter' && (isMac ? e.metaKey : e.ctrlKey) && !e.nativeEvent.isComposing) {
      e.preventDefault()
      props.onSubmit?.()
    }
  }
  return (
    <div>
      <label htmlFor={id} className="mb-1.5 block font-semibold">
        {props.label}
      </label>
      <textarea
        id={id}
        dir="auto"
        rows={3}
        value={props.value}
        maxLength={MAX_NOTE}
        required={props.required}
        data-autofocus={props.autoFocus || undefined}
        aria-describedby={`${id}-hint`}
        onChange={(e) => props.onChange(e.target.value)}
        onKeyDown={keys}
        className="block w-full resize-y rounded-md border border-edge bg-surface px-3 py-2 text-ink placeholder:text-faint"
      />
      <p id={`${id}-hint`} className="mt-1 text-sm text-faint">
        {props.hint ?? (props.onSubmit ? `${isMac ? '⌘' : 'Ctrl'}+Enter sends it.` : '')} {left < 200 && `${left} characters left.`}
      </p>
    </div>
  )
}

interface Props {
  post: Post
  profile: Profile
  notes: ReviewNote[] | undefined
  /** Who reads the notes on the other side: "The writer" or "The desk". */
  reader: string
  onAdded: () => void
}

/** The notes between writer and desk, oldest first, and a box to add one. */
export function NoteThread({ post, profile, notes, reader, onAdded }: Props) {
  const toast = useToast()
  const [text, setText] = useState('')
  const [busy, setBusy] = useState(false)

  const add = async () => {
    if (!text.trim() || busy) return
    setBusy(true)
    try {
      await reviews.addNote(post.id, text.trim())
      setText('')
      onAdded()
    } catch (err) {
      toast({ tone: 'danger', title: 'The note was not added', detail: errorText(err) })
    }
    setBusy(false)
  }

  return (
    <section aria-label="Notes">
      <h3 className="mb-2 font-semibold">Notes</h3>
      {!notes ? (
        <p className="text-soft">Loading the notes…</p>
      ) : notes.length === 0 ? (
        <p className="text-soft">No notes yet.</p>
      ) : (
        <ol className="mb-3 space-y-3">
          {notes.map((n) => {
            const kind = kinds[n.kind]
            const delivery = noteDelivery(n, profile)
            return (
              <li key={n.id} className="rounded-md bg-sunken px-3 py-2">
                <p className="flex flex-wrap items-center gap-x-2 text-sm text-soft">
                  <strong dir="auto" className="text-ink">
                    {n.authorId === profile.user.id ? 'You' : n.authorName || 'Someone'}
                  </strong>
                  <span>{siteWhen(n.createdAt, profile)}</span>
                  {kind && <Badge tone={kind.tone}>{kind.label}</Badge>}
                  {delivery && (
                    <span>
                      <Icon name={profile.hasCompanion ? 'clock-o' : 'laptop'} /> {delivery}
                    </span>
                  )}
                </p>
                {n.body && (
                  <p dir="auto" className="mt-1 whitespace-pre-wrap wrap-anywhere">
                    {n.body}
                  </p>
                )}
              </li>
            )
          })}
        </ol>
      )}
      {!profile.hasCompanion && <NoPluginHint reader={reader} className="mb-3" />}
      <NoteBox label="Add a note" value={text} onChange={setText} onSubmit={add} />
      <Button size="sm" className="mt-2" busy={busy} disabled={!text.trim()} onClick={add}>
        Add note
      </Button>
      {post.wpId === 0 && <p className="mt-2 text-sm text-faint">Notes go to the site once the story is there.</p>}
    </section>
  )
}
