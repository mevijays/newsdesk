import { useState } from 'react'
import { whenUsed } from '../../lib/text'
import { Button, Dialog, Icon, useToast } from '../../ui'
import { SideBySide } from '../compare/SideBySide'
import { differing, fieldsOf } from '../fields'
import { dropRescue, listRescues, type Rescue } from '../rescue'
import type { StorySaver } from '../saver'
import { readable } from './storyText'

/** Offers text that an earlier visit kept in this browser because NewsDesk could not store it. */
export function RescueBanner({ saver }: { saver: StorySaver }) {
  const toast = useToast()
  const [, redraw] = useState(0)
  const [looking, setLooking] = useState<Rescue | null>(null)
  const { post } = saver.getView()
  const offers = listRescues({ postId: post.id }).filter((r) => {
    if (r.key === saver.rescueKey) return false
    if (Object.keys(differing(r.fields, fieldsOf(post))).length) return true
    dropRescue(r.key) // it reached the service after all
    return false
  })
  const r = offers[0]
  if (!r) return null

  const discard = () => {
    dropRescue(r.key)
    setLooking(null)
    redraw((n) => n + 1)
  }
  const use = async () => {
    if (await saver.replaceText(r.fields)) {
      discard()
      toast({ title: 'The kept text is back', detail: 'The text you had is in the history.' })
    } else toast({ tone: 'danger', title: 'It could not be put back yet', detail: 'The kept text stays in this browser. Try again in a moment.' })
  }
  const now = saver.currentText()
  return (
    <div role="alert" className="mb-4 rounded-lg bg-warn-wash p-4">
      <p className="font-semibold">
        <Icon name="life-ring" className="me-1 text-warn" /> Text from {whenUsed(r.at)} could not be saved then. It was kept in this browser.
      </p>
      <div className="mt-3 flex flex-wrap gap-2">
        <Button size="sm" variant="primary" onClick={() => setLooking(r)}>
          Compare
        </Button>
        <Button size="sm" onClick={use}>
          Use the kept text
        </Button>
        <Button size="sm" variant="ghost" onClick={discard}>
          Discard it
        </Button>
      </div>
      {looking && (
        <Dialog
          title="Kept text and the story now"
          onClose={() => setLooking(null)}
          footer={
            <>
              <Button onClick={discard}>Discard kept text</Button>
              <Button variant="primary" onClick={use}>
                Use the kept text
              </Button>
            </>
          }
        >
          <SideBySide
            left={{ label: 'Kept in this browser', text: readable(r.fields.title ?? now.title, r.fields.content ?? now.content) }}
            right={{ label: 'The story now', text: readable(now.title, now.content) }}
          />
        </Dialog>
      )}
    </div>
  )
}
