import { useCallback, useId, useRef, useState } from 'react'
import type { Media } from '../api/types'
import { IconButton, Modal } from '../ui'
import { Library } from './Library'

/** Opens the image library as a dialog. The promise resolves to [] when it is closed. */
export function useImagePicker() {
  const [open, setOpen] = useState<{ multiple: boolean } | null>(null)
  const resolver = useRef<(m: Media[]) => void>(() => {})
  const titleId = useId()

  const pick = useCallback(
    (options: { multiple: boolean }) =>
      new Promise<Media[]>((resolve) => {
        resolver.current(([]))
        resolver.current = resolve
        setOpen(options)
      }),
    [],
  )
  const finish = (items: Media[]) => {
    setOpen(null)
    resolver.current(items)
    resolver.current = () => {}
  }

  const dialog = open && (
    <Modal onClose={() => finish([])} labelledBy={titleId} className="m-auto max-h-[calc(100dvh-2rem)] w-[min(64rem,calc(100vw-2rem))] overflow-y-auto rounded-lg">
      <div className="p-5 sm:p-6">
        <div className="mb-4 flex items-start justify-between gap-4">
          <h2 id={titleId} className="font-serif text-xl/7 font-bold">
            {open.multiple ? 'Choose images' : 'Choose an image'}
          </h2>
          <IconButton icon="times" label="Close" onClick={() => finish([])} className="-me-2 -mt-1.5" />
        </div>
        <Library picking={{ multiple: open.multiple, onPick: finish }} />
      </div>
    </Modal>
  )
  return { pick, dialog }
}
