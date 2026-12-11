import { useState } from 'react'
import { Button, Modal } from '../../ui'
import { SideBySide } from '../compare/SideBySide'
import type { Fields } from '../fields'
import type { StorySaver } from '../saver'
import { readable } from './storyText'

const names: Partial<Record<keyof Fields, string>> = {
  title: 'headline', content: 'text', excerpt: 'summary', slug: 'web address', featuredMediaId: 'featured image',
  categories: 'categories', tags: 'tags', sticky: 'front-page setting', meta: 'language', format: 'format',
}

/** Shown when this story was changed in another window while it had unsaved changes here. */
export function ClashDialog({ saver }: { saver: StorySaver }) {
  const [busy, setBusy] = useState<'mine' | 'theirs' | null>(null)
  const clash = saver.getView().save
  if (clash.kind !== 'clash') return null
  const mine = saver.currentText()
  const other = clash.latest
  const decide = async (choice: 'mine' | 'theirs') => {
    setBusy(choice)
    await saver.resolve(choice)
    setBusy(null)
  }
  const what = clash.fields.map((f) => names[f] ?? f).join(', ')
  return (
    <Modal onClose={() => {}} label="This story was changed in another window" className="m-auto max-h-[calc(100dvh-2rem)] w-[min(64rem,calc(100vw-2rem))] overflow-y-auto rounded-lg">
      <div className="p-5 sm:p-6">
        <h2 className="font-serif text-xl/7 font-bold">This story was changed somewhere else</h2>
        <p className="mt-2 text-soft">
          While you were writing, the {what} changed in another window or tab. Nothing has been thrown away. Choose which version to keep; the other one goes to the
          story’s history, where you can get it back.
        </p>
        <SideBySide className="mt-4" left={{ label: 'Yours, in this window', text: readable(mine.title, mine.content) }} right={{ label: 'The other version', text: readable(other.title, other.content) }} />
        <div className="mt-5 flex flex-wrap justify-end gap-3">
          <Button busy={busy === 'theirs'} onClick={() => decide('theirs')}>
            Take the other version
          </Button>
          <Button variant="primary" data-autofocus busy={busy === 'mine'} onClick={() => decide('mine')}>
            Keep mine
          </Button>
        </div>
      </div>
    </Modal>
  )
}
