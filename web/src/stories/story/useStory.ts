import { useEffect, useLayoutEffect, useRef, useState, useSyncExternalStore } from 'react'
import type { EditorHandle } from '../../editor/contract'
import { useSync } from '../../state/sync'
import { storyStats } from '../editor'
import type { StorySaver } from '../saver'

/** Ties an open story screen to its saver: the editor, the headline field, the sync poller and the page lifecycle. */
export function useStory(saver: StorySaver) {
  const view = useSyncExternalStore(saver.subscribe, saver.getView)
  const editor = useRef<EditorHandle>(null)
  const titleComposing = useRef(false)
  const { change } = useSync()

  // A layout effect, so it is cleaned up while the editor below can still be read.
  useLayoutEffect(
    () =>
      saver.attach({
        getContent: () => editor.current?.getContent() ?? null,
        isComposing: () => titleComposing.current || (editor.current?.isComposing() ?? false),
      }),
    [saver],
  )

  const firstChange = useRef(change)
  useEffect(() => {
    if (change !== firstChange.current) void saver.refresh()
  }, [change, saver])

  const [stats, setStats] = useState(() => storyStats(view.load.content))
  // The text as typed, a moment after typing stops, for counts and the checklist.
  const [content, setContent] = useState(view.load.content)
  const statsTimer = useRef<ReturnType<typeof setTimeout>>(undefined)
  const countSoon = () => {
    clearTimeout(statsTimer.current)
    statsTimer.current = setTimeout(() => {
      const text = saver.currentText().content
      setStats(storyStats(text))
      setContent(text)
    }, 500)
  }
  useEffect(() => {
    setStats(storyStats(view.load.content))
    setContent(view.load.content)
  }, [view.load.content])
  useEffect(() => () => clearTimeout(statsTimer.current), [])

  return {
    view,
    editor,
    stats,
    content,
    onTextChange: () => {
      saver.textChanged()
      countSoon()
    },
    titleEvents: {
      onCompositionStart: () => (titleComposing.current = true),
      onCompositionEnd: () => (titleComposing.current = false),
    },
  }
}
