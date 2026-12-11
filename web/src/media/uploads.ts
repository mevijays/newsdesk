import { useCallback, useRef, useState } from 'react'
import { errorText } from '../api/client'
import { media } from '../api/media'
import type { Media } from '../api/types'

export interface Upload {
  key: number
  name: string
  state: 'waiting' | 'sending' | 'done' | 'failed'
  error?: string
  media?: Media
}

const AT_ONCE = 2
const ACCEPTED = /^image\/(jpeg|png|gif|webp)$/
const MAX_BYTES = 50 * 1024 * 1024

/** Uploads several files, two at a time, each with its own result. */
export function useUploads(profileId: string, onDone: (m: Media) => void) {
  const [list, setList] = useState<Upload[]>([])
  const queue = useRef<{ key: number; file: File }[]>([])
  const running = useRef(0)
  const next = useRef(1)
  const done = useRef(onDone)
  done.current = onDone

  const update = (key: number, change: Partial<Upload>) => setList((all) => all.map((u) => (u.key === key ? { ...u, ...change } : u)))

  const pump = useCallback(() => {
    while (running.current < AT_ONCE && queue.current.length) {
      const { key, file } = queue.current.shift()!
      running.current++
      update(key, { state: 'sending' })
      media.upload(profileId, file).then(
        (m) => {
          update(key, { state: 'done', media: m })
          done.current(m)
        },
        (err) => update(key, { state: 'failed', error: errorText(err) }),
      ).finally(() => {
        running.current--
        pump()
      })
    }
  }, [profileId])

  const add = useCallback(
    (files: Iterable<File>) => {
      const added: Upload[] = []
      for (const file of files) {
        const key = next.current++
        const problem = !ACCEPTED.test(file.type)
          ? 'This is not a picture NewsDesk can use. Use JPEG, PNG, GIF or WebP.'
          : file.size > MAX_BYTES
            ? 'This picture is larger than 50 MB.'
            : ''
        added.push({ key, name: file.name, state: problem ? 'failed' : 'waiting', error: problem || undefined })
        if (!problem) queue.current.push({ key, file })
      }
      setList((all) => [...all.filter((u) => u.state !== 'done'), ...added])
      pump()
    },
    [pump],
  )

  const clear = useCallback(() => setList((all) => all.filter((u) => u.state === 'waiting' || u.state === 'sending')), [])
  return { list, add, clear }
}
