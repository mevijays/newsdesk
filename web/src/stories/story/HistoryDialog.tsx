import { useState } from 'react'
import { stories } from '../../api/stories'
import type { PostVersion } from '../../api/types'
import { whenUsed } from '../../lib/text'
import { useLive } from '../../state/sync'
import { Button, IconButton, Modal, Skeleton, Spinner, useToast } from '../../ui'
import { SideBySide } from '../compare/SideBySide'
import type { StorySaver } from '../saver'
import { readable } from './storyText'

const reasons: Record<PostVersion['reason'], string> = {
  autosave: 'Saved while writing',
  manual: 'Saved by you',
  before_sync: 'Before sending to the site',
  before_ai: 'Before an AI change',
  conflict: 'Before taking the site’s version',
}

export function HistoryDialog({ saver, onClose }: { saver: StorySaver; onClose: () => void }) {
  const toast = useToast()
  const id = saver.getView().post.id
  const versions = useLive((signal) => stories.versions(id, { signal }), [id])
  const [chosen, setChosen] = useState<PostVersion | null>(null)
  const [busy, setBusy] = useState(false)

  const choose = async (v: PostVersion) => {
    setChosen({ ...v, content: undefined })
    setChosen(await stories.version(id, v.id))
  }
  const use = async () => {
    if (!chosen || chosen.content === undefined) return
    setBusy(true)
    const ok = await saver.replaceText({ title: chosen.title, content: chosen.content })
    setBusy(false)
    if (ok) {
      toast({ title: 'Older version back in place', detail: 'The text you had is kept in the history.' })
      onClose()
    } else toast({ tone: 'danger', title: 'The older version was not put back', detail: 'Nothing was lost. Try again in a moment.' })
  }

  const now = saver.currentText()
  return (
    <Modal onClose={onClose} label="History" className="m-auto max-h-[calc(100dvh-2rem)] w-[min(72rem,calc(100vw-2rem))] overflow-y-auto rounded-lg">
      <div className="p-5 sm:p-6">
        <div className="mb-4 flex items-start justify-between gap-4">
          <h2 className="font-serif text-xl/7 font-bold">History</h2>
          <IconButton icon="times" label="Close" onClick={onClose} className="-me-2 -mt-1.5" />
        </div>
        <div className="grid gap-5 md:grid-cols-[16rem_1fr]">
          <div>
            {!versions.data ? (
              <Skeleton className="h-40" />
            ) : !versions.data.length ? (
              <p className="text-soft">No earlier versions yet. NewsDesk keeps one every few minutes while you write, and one each time you send the story.</p>
            ) : (
              <ul className="space-y-1">
                {versions.data.map((v) => (
                  <li key={v.id}>
                    <button
                      type="button"
                      aria-pressed={chosen?.id === v.id}
                      onClick={() => choose(v)}
                      className="w-full rounded-md px-3 py-2 text-start hover:bg-sunken aria-pressed:bg-accent-wash"
                    >
                      <span className="block font-semibold">{whenUsed(v.createdAt)}</span>
                      <span className="block text-sm text-soft">{reasons[v.reason]}</span>
                    </button>
                  </li>
                ))}
              </ul>
            )}
          </div>
          <div aria-live="polite">
            {!chosen ? (
              <p className="text-soft">Choose a version to compare it with the text you have now.</p>
            ) : chosen.content === undefined ? (
              <Spinner label="Loading the version" />
            ) : (
              <>
                <SideBySide left={{ label: `Version from ${whenUsed(chosen.createdAt)}`, text: readable(chosen.title, chosen.content) }} right={{ label: 'Now', text: readable(now.title, now.content) }} />
                <div className="mt-4 flex justify-end">
                  <Button variant="primary" busy={busy} onClick={use}>
                    Use this version
                  </Button>
                </div>
              </>
            )}
          </div>
        </div>
      </div>
    </Modal>
  )
}
