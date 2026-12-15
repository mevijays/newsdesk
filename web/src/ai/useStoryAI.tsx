import { useCallback, useEffect, useRef, useState, type RefObject } from 'react'
import { ApiError, errorText } from '../api/client'
import type { AIParagraph, Issue, RewriteMode, StoryLanguage } from '../api/types'
import type { EditorHandle, RewriteSource } from '../editor/contract'
import { plainText } from '../editor'
import type { Fields } from '../stories/fields'
import type { StorySaver } from '../stories/saver'
import type { MenuItem } from '../ui'
import { useToast } from '../ui'
import { aiApi } from './api'
import { applyToText, checkTitle, keepBeforeAI, mark, nextOpen, openOf, shiftTitle, typeInto, type Item } from './review'
import { ReviewPanel, type ReviewView } from './ReviewPanel'
import { MODES, RewriteDialog, type RewriteView } from './RewriteDialog'

const isMac = typeof navigator !== 'undefined' && /Mac|iPhone|iPad/.test(navigator.platform)
const undoKey = isMac ? '⌘Z' : 'Ctrl+Z'

const failure = (err: unknown): Issue =>
  err instanceof ApiError && err.issue
    ? err.issue
    : { code: 'internal', severity: 'error', title: 'The AI request did not work', detail: errorText(err), fix: 'Try again.' }

interface Options {
  saver: StorySaver
  editor: RefObject<EditorHandle | null>
  title: RefObject<HTMLTextAreaElement | null>
  postId: string
  fields: Fields
  /** False hides every AI control: no endpoint, or the story may not be changed. */
  enabled: boolean
}

/** AI review and rewrite for the story screen. Nothing reaches the story unless the writer accepts it. */
export function useStoryAI({ saver, editor, title, postId, fields, enabled }: Options) {
  const toast = useToast()
  const language = ((fields.meta.language as StoryLanguage | undefined) ?? 'auto') as StoryLanguage
  const [review, setReview] = useState<ReviewView | null>(null)
  const [focusId, setFocusId] = useState<string | null>(null)
  const [rewrite, setRewrite] = useState<RewriteView | null>(null)
  const reviewing = useRef<AbortController | null>(null)
  const rewriting = useRef<AbortController | null>(null)
  const source = useRef<RewriteSource | null>(null)
  const kept = useRef(false) // a history entry was made for this review

  useEffect(
    () => () => {
      reviewing.current?.abort()
      rewriting.current?.abort()
    },
    [],
  )
  const ai = () => editor.current?.ai

  const setItems = (change: (items: Item[]) => Item[]) => setReview((r) => (r?.items ? { ...r, items: change(r.items) } : r))

  // --- Review ---------------------------------------------------------------------------------

  const check = async (lang: StoryLanguage = language) => {
    const handle = ai()
    if (!handle) return
    reviewing.current?.abort()
    const ctl = (reviewing.current = new AbortController())
    handle.clear()
    kept.current = false
    setFocusId(null)
    setReview({ busy: true, issue: null, items: null, dropped: 0, model: '', language: lang, checkedLanguage: null })
    const paragraphs: AIParagraph[] = handle.readBlocks()
    const headline = saver.currentText().title
    try {
      const res = await aiApi.review({ postId, language: lang, title: headline, paragraphs }, ctl.signal)
      const body = res.suggestions.filter((s) => s.key !== 'title')
      const outdated = new Set(ai()?.show(body) ?? body.map((s) => s.id))
      let items: Item[] = res.suggestions.map((s) => ({ ...s, state: outdated.has(s.id) ? 'outdated' : 'open' }))
      items = checkTitle(items, saver.currentText().title)
      setReview({ busy: false, issue: null, items, dropped: res.dropped, model: res.model, language: lang, checkedLanguage: lang })
    } catch (err) {
      if (ctl.signal.aborted) return
      setReview((r) => r && { ...r, busy: false, issue: failure(err), checkedLanguage: lang })
    }
  }

  const stop = () => {
    reviewing.current?.abort()
    setReview((r) => r && { ...r, busy: false, checkedLanguage: r.checkedLanguage ?? r.language })
  }

  const closeReview = () => {
    reviewing.current?.abort()
    ai()?.clear()
    setReview(null)
    editor.current?.focus()
  }

  const beforeChange = async () => {
    if (kept.current) return
    kept.current = true
    await keepBeforeAI(saver)
  }

  const applyTitle = (item: Item): boolean => {
    const now = saver.currentText().title
    const next = applyToText(now, item)
    if (next === null) return false
    const el = title.current
    if (!el || !typeInto(el, item.start, item.end, item.replace)) saver.change({ title: next })
    return true
  }

  const accept = async (ids: string[]) => {
    const items = review?.items ?? []
    const chosen = items.filter((i) => ids.includes(i.id) && i.state === 'open')
    if (!chosen.length) return
    await beforeChange()
    const body = chosen.filter((i) => i.key !== 'title')
    const applied = new Set(ai()?.apply(body.map(({ id, find, replace }) => ({ id, find, replace }))) ?? [])
    let next = mark(items, applied, 'accepted')
    next = mark(
      next,
      body.filter((i) => !applied.has(i.id)).map((i) => i.id),
      'outdated',
    )
    // Headline suggestions one after another, each moving the ones after it.
    for (const t of chosen.filter((i) => i.key === 'title').sort((a, b) => b.start - a.start)) {
      const current = next.find((i) => i.id === t.id)!
      if (applyTitle(current)) next = shiftTitle(mark(next, [t.id], 'accepted'), current)
      else next = mark(next, [t.id], 'outdated')
    }
    setItems(() => next)
    setFocusId(nextOpen(next, ids[0]!))
    if (applied.size > 1) toast({ title: `${applied.size} suggestions accepted`, detail: `Press ${undoKey} in the text to undo them together.` })
  }

  const reject = (id: string) => {
    ai()?.drop([id])
    setItems((items) => {
      const next = mark(items, [id], 'rejected')
      setFocusId(nextOpen(next, id))
      return next
    })
  }

  const acceptKind = (kind: string) => void accept(openOf(review?.items ?? [], kind).map((i) => i.id))

  const setLanguage = (l: StoryLanguage) => {
    saver.change({ meta: { ...fields.meta, language: l } })
    setReview((r) => r && { ...r, language: l })
  }

  /** Called after every change of the text: suggestions whose text changed become outdated. */
  const textChanged = useCallback(() => {
    setReview((r) => {
      if (!r?.items) return r
      const open = r.items.filter((i) => i.state === 'open' && i.key !== 'title').map((i) => i.id)
      const stale = open.length ? (editor.current?.ai.outdated(open) ?? []) : []
      return stale.length ? { ...r, items: mark(r.items, stale, 'outdated') } : r
    })
  }, [editor])

  useEffect(() => {
    setReview((r) => (r?.items ? { ...r, items: checkTitle(r.items, fields.title) } : r))
  }, [fields.title])

  // --- Rewrite --------------------------------------------------------------------------------

  const runRewrite = async (mode: RewriteMode, from: RewriteSource) => {
    rewriting.current?.abort()
    const ctl = (rewriting.current = new AbortController())
    source.current = from
    const scope = from.whole ? 'story' : 'selection'
    setRewrite({ mode, scope, original: from.text, streamed: '', result: null, issue: null, busy: true, used: [], moved: false, previous: null })
    const all = plainText(saver.currentText().content)
    try {
      const result = await aiApi.rewrite(
        { postId, language, mode, text: from.text, context: from.whole ? '' : all },
        (chunk) => setRewrite((v) => v && { ...v, streamed: v.streamed + chunk }),
        ctl.signal,
      )
      setRewrite((v) => v && { ...v, busy: false, result })
    } catch (err) {
      if (ctl.signal.aborted) return
      setRewrite((v) => v && { ...v, busy: false, issue: failure(err) })
    }
  }

  const startRewrite = (mode: RewriteMode) => {
    const handle = ai()
    if (!handle) return
    // Headlines and summaries are about the whole story unless text is selected.
    const selected = handle.selection()
    if (selected?.objects) {
      handle.forget()
      toast({ tone: 'warn', title: 'Select text only', detail: 'The selection holds a picture or another block that a rewrite would remove.' })
      return
    }
    const from = selected ?? handle.story()
    if (!from) {
      toast({ tone: 'warn', title: 'There is no text to rewrite yet' })
      return
    }
    void runRewrite(mode, from)
  }

  const closeRewrite = () => {
    rewriting.current?.abort()
    ai()?.forget()
    setRewrite(null)
  }

  const acceptRewrite = async () => {
    const from = source.current
    if (!rewrite?.result || !from) return
    await keepBeforeAI(saver)
    if (!ai()?.replace(from, rewrite.result.text)) {
      setRewrite((v) => v && { ...v, moved: true })
      return
    }
    setRewrite(null)
    toast({ title: 'The new text is in the story', detail: `Press ${undoKey} in the text to undo it. The earlier text is also in the history.` })
    editor.current?.focus()
  }

  const takeExcerpt = () => {
    if (!rewrite?.result) return
    saver.change({ excerpt: rewrite.result.text })
    toast({ title: 'The summary is now the excerpt', detail: 'You can change it in the story details.' })
    closeRewrite()
  }

  /** The dialog stays open to try other options, so it offers its own undo: the headline field is behind it. */
  const pickHeadline = async (text: string) => {
    const now = saver.currentText().title
    if (!rewrite?.used.length) await keepBeforeAI(saver)
    saver.change({ title: text })
    setRewrite((v) => v && { ...v, used: [...v.used, text], previous: v.previous ?? now })
  }

  const undoHeadline = () => {
    if (rewrite?.previous === null || rewrite?.previous === undefined) return
    saver.change({ title: rewrite.previous })
    setRewrite((v) => v && { ...v, previous: null })
  }

  const menu: MenuItem[] = enabled
    ? [
        { label: 'Check spelling and grammar', icon: 'check-square-o', onSelect: () => void check() },
        ...MODES.map((m, i) => ({ label: m.label, icon: i === 0 ? 'pencil' : undefined, divider: i === 0, onSelect: () => startRewrite(m.mode) })),
      ]
    : []

  /** The review panel; docked takes the place of the story details on wide screens. */
  const panel = (docked: boolean) =>
    review && (
      <ReviewPanel
        docked={docked}
        view={review}
        focusId={focusId}
        onLanguage={setLanguage}
        onCheck={() => void check(review.language)}
        onCancel={stop}
        onAccept={(id) => void accept([id])}
        onReject={reject}
        onAcceptKind={acceptKind}
        onShow={(id) => ai()?.focus(id)}
        onClose={closeReview}
      />
    )

  const dialog = (
    <>
      {rewrite && (
        <RewriteDialog
          view={rewrite}
          headline={fields.title}
          onAccept={() => void acceptRewrite()}
          onExcerpt={takeExcerpt}
          onHeadline={(t) => void pickHeadline(t)}
          onUndoHeadline={undoHeadline}
          onRetry={() => source.current && void runRewrite(rewrite.mode, source.current)}
          onClose={closeRewrite}
        />
      )}
    </>
  )

  return { menu, panel, dialog, textChanged, reviewOpen: !!review, closeReview }
}
