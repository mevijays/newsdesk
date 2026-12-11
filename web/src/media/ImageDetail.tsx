import { useEffect, useId, useRef, useState } from 'react'
import { ApiError, errorText } from '../api/client'
import { media, mediaFile, type MediaPatch } from '../api/media'
import type { Media } from '../api/types'
import { Button, Field, IconButton, Input, Modal, useToast } from '../ui'
import { Cropper } from './Cropper'

const size = (bytes: number) => (bytes > 1_000_000 ? `${(bytes / 1_000_000).toFixed(1)} MB` : `${Math.round(bytes / 1000)} KB`)

interface Props {
  image: Media
  canEdit: boolean
  onClose: () => void
  onChanged: (m: Media | null) => void
}

/** Alt text, caption and credit, and the image tools. Fields are saved when they lose focus. */
export function ImageDetail({ image, canEdit, onClose, onChanged }: Props) {
  const toast = useToast()
  const titleId = useId()
  const [current, setCurrent] = useState(image)
  const [draft, setDraft] = useState<MediaPatch>({})
  const [cropping, setCropping] = useState(false)
  const [confirmDelete, setConfirmDelete] = useState(false)
  const [problem, setProblem] = useState('')
  const value = (k: keyof MediaPatch) => draft[k] ?? current[k]
  const pending = useRef<MediaPatch>({})
  pending.current = draft

  const save = async (k: keyof MediaPatch) => {
    const v = draft[k]
    if (v === undefined || v === current[k]) return
    try {
      const saved = await media.update(current.id, { [k]: v })
      setCurrent(saved)
      setDraft(({ [k]: _, ...rest }) => rest)
      onChanged(saved)
    } catch (err) {
      toast({ tone: 'danger', title: 'Not saved', detail: errorText(err) })
    }
  }
  // Closing the window saves what was typed last.
  useEffect(
    () => () => {
      const left = Object.fromEntries(Object.entries(pending.current).filter(([k, v]) => v !== image[k as keyof MediaPatch]))
      if (Object.keys(left).length) void media.update(image.id, left).then(onChanged, () => {})
    },
    [],
  )

  const remove = async () => {
    try {
      await media.remove(current.id)
      onChanged(null)
      onClose()
      toast({ title: 'Image removed from this computer' })
    } catch (err) {
      setConfirmDelete(false)
      setProblem(err instanceof ApiError && err.code === 'in_use' ? `${err.message} Remove it from the story first, then delete it here.` : errorText(err))
    }
  }

  const field = (k: 'altText' | 'caption' | 'credit', label: string, hint?: string) => (
    <Field label={label} hint={hint}>
      <Input value={value(k) ?? ''} readOnly={!canEdit} onChange={(e) => setDraft({ ...draft, [k]: e.target.value })} onBlur={() => save(k)} />
    </Field>
  )

  return (
    <Modal onClose={onClose} labelledBy={titleId} className="m-auto max-h-[calc(100dvh-2rem)] w-[min(64rem,calc(100vw-2rem))] overflow-y-auto rounded-lg">
      <div className="p-5 sm:p-6">
        <div className="mb-4 flex items-start justify-between gap-4">
          <h2 id={titleId} className="font-serif text-xl/7 font-bold wrap-anywhere">
            {cropping ? 'Crop, turn or shrink' : current.fileName}
          </h2>
          <IconButton icon="times" label="Close" onClick={onClose} className="-me-2 -mt-1.5" />
        </div>
        {cropping ? (
          <Cropper
            image={current}
            onCancel={() => setCropping(false)}
            onDone={(m) => {
              onChanged(m)
              setCurrent(m)
              setCropping(false)
            }}
          />
        ) : (
          <div className="grid gap-6 md:grid-cols-[3fr_2fr]">
            <div>
              <img src={mediaFile(current.id, 'full')} alt={current.altText} className="max-h-[60vh] w-full rounded-md bg-sunken object-contain" />
              <p className="mt-2 text-sm text-faint">
                {current.width} × {current.height} pixels, {size(current.size)}.{' '}
                {current.uploadState === 'uploaded' ? 'On the site too.' : 'Only on this computer; it goes to the site with the first story that uses it.'}
              </p>
            </div>
            <div className="space-y-4">
              {field('altText', 'Description for people who cannot see it', 'Say what the picture shows, in a sentence. Screen readers and search engines read this.')}
              {field('caption', 'Caption')}
              {field('credit', 'Credit', 'Photographer or agency.')}
              <Field label="File name" hint={current.uploadState === 'uploaded' ? 'It cannot change once the image is on the site.' : undefined}>
                <Input
                  value={(value('fileName') ?? '').replace(/\.\w+$/, '')}
                  readOnly={!canEdit || current.uploadState === 'uploaded'}
                  onChange={(e) => setDraft({ ...draft, fileName: e.target.value })}
                  onBlur={() => save('fileName')}
                />
              </Field>
              {problem && (
                <p role="alert" className="text-danger">
                  {problem}
                </p>
              )}
              {canEdit && (
                <div className="flex flex-wrap gap-3 border-t border-line pt-4">
                  <Button icon="crop" onClick={() => setCropping(true)}>
                    Crop, turn or shrink
                  </Button>
                  {confirmDelete ? (
                    <Button variant="danger" data-autofocus onClick={remove}>
                      Yes, delete it
                    </Button>
                  ) : (
                    <Button icon="trash-o" className="text-danger" onClick={() => setConfirmDelete(true)}>
                      Delete
                    </Button>
                  )}
                </div>
              )}
            </div>
          </div>
        )}
      </div>
    </Modal>
  )
}
