import { useId, useState, type ReactNode } from 'react'
import { mediaFile } from '../../api/media'
import type { Media, Profile, Term } from '../../api/types'
import { formatSite, fromSiteInput, localTimeIfDifferent, quickTimes, toSiteInput, zoneName } from '../../lib/siteTime'
import { Button, Dialog, Field, Icon, Input } from '../../ui'
import type { Fields } from '../fields'
import type { Move } from '../publishing'
import { headline } from '../words'

interface Props {
  move: Move
  fields: Fields
  profile: Profile
  categories: Term[]
  featured: Media | null
  /** For a story that already has a time. */
  scheduledAt: string | null
  onClose: () => void
  onConfirm: (scheduledAt: string | null) => Promise<void>
  /** For other uses, such as approving: the dialog's title, the confirming button and more fields. */
  title?: string
  confirmLabel?: string
  children?: ReactNode
}

/** What is missing before readers see the story. None of it stops publishing. */
export function warnings(fields: Fields, featured: Media | null): string[] {
  const out: string[] = []
  if (!fields.title.trim()) out.push('The story has no headline.')
  if (!fields.categories.length) out.push('No category is chosen.')
  if (!fields.featuredMediaId) out.push('There is no featured image.')
  else if (featured && !featured.altText.trim()) out.push('The featured image has no description for people who cannot see it.')
  const bare = fields.content.match(/<img\b[^>]*\balt=""/g)?.length ?? 0
  if (bare) out.push(`${bare} ${bare === 1 ? 'picture' : 'pictures'} in the text ${bare === 1 ? 'has' : 'have'} no description.`)
  return out
}

/** Confirms publishing or scheduling with a short summary, and picks the time on the site's clock. */
export function PublishDialog({ move, fields, profile, categories, featured, scheduledAt, onClose, onConfirm, title, confirmLabel, children }: Props) {
  const quick = quickTimes(profile)
  const [value, setValue] = useState(() =>
    scheduledAt && Date.parse(scheduledAt) > Date.now() ? toSiteInput(scheduledAt, profile) : (quick.find((q) => q.label === 'Tomorrow 6:00') ?? quick[0])?.value ?? '',
  )
  const [busy, setBusy] = useState(false)
  const timeId = useId()
  const at = move.pickTime ? fromSiteInput(value, profile) : null
  const past = !!at && at.getTime() < Date.now() + 60_000
  const problem = move.pickTime && (!at ? 'Choose a date and time.' : past ? 'This time has passed. Choose a later one, or publish now.' : '')
  const local = at && localTimeIfDifferent(at, profile)
  const names = categories.filter((c) => fields.categories.includes(c.wpId)).map((c) => c.name)
  const warn = warnings(fields, featured)

  const confirm = async () => {
    if (problem) return
    setBusy(true)
    try {
      await onConfirm(at ? at.toISOString() : null)
    } finally {
      setBusy(false)
    }
  }

  const verb = move.pickTime ? 'Schedule' : move.status === 'publish' ? 'Publish' : move.label
  return (
    <Dialog
      title={title ?? (move.pickTime ? 'Schedule this story' : 'Publish this story?')}
      onClose={onClose}
      footer={
        <>
          <Button onClick={onClose}>Not yet</Button>
          <Button variant="primary" data-autofocus={!move.pickTime || undefined} busy={busy} disabled={!!problem} onClick={confirm}>
            {confirmLabel ?? verb}
          </Button>
        </>
      }
    >
      <div className="flex gap-4">
        {featured && <img src={mediaFile(featured.id, 'thumb')} alt="" className="size-20 shrink-0 rounded-md object-cover" />}
        <dl className="min-w-0 space-y-1">
          <dt className="sr-only">Headline</dt>
          <dd dir="auto" className="font-serif text-lg/7 font-bold">
            {headline(fields.title)}
          </dd>
          <dt className="sr-only">Categories</dt>
          <dd dir="auto" className="text-soft">
            {names.length ? names.join(', ') : 'No category'}
          </dd>
          {!move.pickTime && (
            <>
              <dt className="sr-only">When</dt>
              <dd className="text-soft">Goes live as soon as the site answers</dd>
            </>
          )}
        </dl>
      </div>

      {move.pickTime && (
        <fieldset className="mt-5">
          <legend className="mb-2 font-semibold">When should it go out?</legend>
          <div className="mb-3 flex flex-wrap gap-2">
            {quick.map((q) => (
              <Button key={q.label} size="sm" variant={q.value === value ? 'primary' : 'secondary'} aria-pressed={q.value === value} onClick={() => setValue(q.value)}>
                {q.label}
              </Button>
            ))}
          </div>
          <Field label={<span id={timeId}>Date and time on the site’s clock ({zoneName(profile)})</span>} error={problem || undefined}>
            <Input data-autofocus type="datetime-local" value={value} onChange={(e) => setValue(e.target.value)} />
          </Field>
          {at && !problem && (
            <p className="mt-2 text-sm text-soft">
              {formatSite(at, profile, 'full')}
              {local && <span className="block">That is {local} on this computer.</span>}
            </p>
          )}
          <p className="mt-2 text-sm text-faint">The site publishes it at this time, even when this computer is off.</p>
        </fieldset>
      )}

      {children}

      {warn.length > 0 && (
        <div className="mt-5 rounded-md bg-warn-wash p-3">
          <p className="font-semibold">Before you {verb.toLowerCase()}</p>
          <ul className="mt-1 space-y-0.5">
            {warn.map((w) => (
              <li key={w} className="flex gap-2">
                <Icon name="exclamation-triangle" className="mt-1 text-warn" /> {w}
              </li>
            ))}
          </ul>
          <p className="mt-1 text-sm text-soft">You can still go ahead.</p>
        </div>
      )}
    </Dialog>
  )
}
