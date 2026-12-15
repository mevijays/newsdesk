import { useEffect, useMemo, useRef, useState, type FocusEvent } from 'react'
import { Link, useLocation, useNavigate } from 'react-router'
import { useStoryAI } from '../../ai/useStoryAI'
import { errorText } from '../../api/client'
import { imageUrl, media } from '../../api/media'
import { stories } from '../../api/stories'
import type { Media } from '../../api/types'
import type { EditorHandle, EditorHost } from '../../editor/contract'
import { can } from '../../lib/abilities'
import { cx } from '../../lib/cx'
import { useImagePicker } from '../../media/picker'
import { useFocusMode } from '../../shell/layout'
import { useApp } from '../../state/app'
import { useProfile } from '../../state/profile'
import { useLive } from '../../state/sync'
import { Button, Icon, IconButton, Menu, Modal, useToast } from '../../ui'
import { StoryEditor } from '../editor'
import { TemplateOffer } from '../templates/TemplatePicker'
import { FixContext, useChecklist } from '../checklist/Checklist'
import type { FixTarget } from '../checklist/rules'
import { canEditStory, moves, type Move } from '../publishing'
import type { StorySaver } from '../saver'
import { useTerms } from '../terms'
import { headline } from '../words'
import { IssueBanner, QueueBanner } from './Banners'
import { ClashDialog } from './ClashDialog'
import { EditorGuard } from './EditorGuard'
import { HistoryDialog } from './HistoryDialog'
import { PreviewDialog } from './PreviewDialog'
import { PublishDialog } from './PublishDialog'
import { PublishControls, useSubmit } from './PublishControls'
import { RescueBanner } from './RescueBanner'
import { SaveStatus } from './SaveStatus'
import { SidePanel } from './SidePanel'
import { languageTag } from './storyText'
import { useStory } from './useStory'

const isMac = typeof navigator !== 'undefined' && /Mac|iPhone|iPad/.test(navigator.platform)

export function StoryWorkspace({ saver }: { saver: StorySaver }) {
  const profile = useProfile()
  const navigate = useNavigate()
  const toast = useToast()
  const { state } = useLocation()
  const { focus, setFocus } = useFocusMode()
  const { view, editor, stats, content: liveContent, onTextChange, titleEvents } = useStory(saver)
  const { post, fields, save, load } = view
  const categories = useTerms('category')
  const tags = useTerms('post_tag')
  const { pick, dialog: pickerDialog } = useImagePicker()
  const [panel, setPanel] = useState(false)
  const [reopened, setReopened] = useState<{ round: number; content: string; loadKey: number } | null>(null)
  const [dialog, setDialog] = useState<'history' | 'preview' | 'publishNow' | 'newTime' | 'trash' | null>(null)
  const submit = useSubmit(saver)
  const heading = useRef<HTMLHeadingElement>(null)
  // The heading takes focus once, so the new screen is announced; typing a headline must not move focus.
  useEffect(() => {
    if (!document.activeElement || document.activeElement === document.body) heading.current?.focus({ preventScroll: true })
  }, [])
  useEffect(() => void (document.title = `${headline(fields.title)} · NewsDesk`), [fields.title])
  const title = useRef<HTMLTextAreaElement>(null)
  const readOnly = !canEditStory(profile.user, post) || post.status === 'trash'
  const { settings } = useApp()
  // AI stays out of sight until the publisher has set up an endpoint.
  const assistant = useStoryAI({ saver, editor, title, postId: post.id, fields, enabled: !!settings.aiBaseUrl && !readOnly })
  const featured = useLive(
    async (signal) => (fields.featuredMediaId ? media.get(fields.featuredMediaId, { signal }).catch(() => null) : null),
    [fields.featuredMediaId],
  ).data ?? null

  // A new story starts in the headline.
  useEffect(() => {
    if ((state as { fresh?: boolean } | null)?.fresh) title.current?.focus()
  }, [state])

  // Keeps the headline field as tall as its text.
  useEffect(() => {
    const t = title.current
    if (!t) return
    t.style.height = 'auto'
    t.style.height = `${t.scrollHeight}px`
  }, [fields.title, focus])

  // The editor's toolbar sticks just below this screen's bar.
  const bar = useRef<HTMLDivElement>(null)
  const [barHeight, setBarHeight] = useState(0)
  useEffect(() => {
    const el = bar.current
    if (!el || typeof ResizeObserver === 'undefined') return
    const ro = new ResizeObserver(() => setBarHeight(el.offsetHeight))
    ro.observe(el)
    return () => ro.disconnect()
  }, [])

  // Keeps the reading position when the text is replaced by a newer copy.
  const scroll = useRef(0)
  scroll.current = typeof window === 'undefined' ? 0 : window.scrollY
  useEffect(() => {
    if (load.key > 1) window.scrollTo({ top: scroll.current })
  }, [load.key])

  useEffect(() => {
    const keys = (e: KeyboardEvent) => {
      if ((isMac ? e.metaKey : e.ctrlKey) && e.key.toLowerCase() === 's') {
        e.preventDefault()
        void saver.saveVersion().then((ok) => ok && toast({ title: 'Saved', detail: 'This version is kept in the history.' }))
      }
    }
    document.addEventListener('keydown', keys)
    return () => document.removeEventListener('keydown', keys)
  }, [saver, toast])

  const host: EditorHost = useMemo(
    () => ({
      pickImages: pick,
      uploadImage: async (file) => {
        if (!can(profile.user, 'upload_files')) throw new Error('Your account cannot add images on this site.')
        try {
          return await media.upload(profile.id, file)
        } catch (err) {
          throw new Error(errorText(err))
        }
      },
      canUseImages: can(profile.user, 'upload_files'),
      imageUrl: (src) => imageUrl(profile, src),
      notify: (message, tone) => toast({ title: message, tone: tone === 'danger' ? 'danger' : 'ok' }),
    }),
    [pick, profile, toast],
  )

  const leftBlur = (e: FocusEvent) => {
    if (!e.currentTarget.contains(e.relatedTarget as Node | null)) void saver.save()
  }

  const pickFeatured = async () => {
    const [m] = await pick({ multiple: false })
    if (m) saver.change({ featuredMediaId: m.id })
  }
  const insertImages = async () => {
    const items: Media[] = await pick({ multiple: true })
    if (items.length) editor.current?.insertImages(items)
  }
  const trash = async () => {
    try {
      await saver.act((p) => stories.trash(p.id), true)
      toast({ title: 'Moved to the trash', detail: post.wpId ? 'It is also moved to the trash on the site.' : undefined })
      navigate(`/p/${profile.id}/stories`)
    } catch (err) {
      toast({ tone: 'danger', title: 'Not moved to the trash', detail: errorText(err) })
    }
    setDialog(null)
  }
  const restore = async () => {
    try {
      await saver.act((p) => stories.restore(p.id), false)
      toast({ title: 'Restored as a draft' })
    } catch (err) {
      toast({ tone: 'danger', title: 'Not restored', detail: errorText(err) })
    }
  }

  const checklist = useChecklist({ story: { ...fields, content: liveContent }, featured, categories, profile }, { delay: 1500 })
  const fix = useFixer({ title, editor, pickFeatured, setPanel, focus, setFocus, closeReview: () => assistant.reviewOpen && assistant.closeReview() })
  const empty = !readOnly && post.status !== 'trash' && !fields.title.trim() && isBlank(liveContent)
  const applyTemplate = (content: string, language: string) => {
    saver.change({ content, meta: { ...fields.meta, language: language as 'en' } })
    setReopened({ round: (reopened?.round ?? 0) + 1, content, loadKey: load.key })
    // Once the editor holds the template: counts and the checklist follow, and the headline comes first.
    setTimeout(() => {
      onTextChange()
      title.current?.focus()
    }, 0)
  }

  const all = moves(profile.user, post)
  const scheduleMove: Move = all.more.find((m) => m.pickTime) ?? { id: 'schedule', label: 'Schedule', status: 'future', pickTime: true, goesLive: true }
  const panelProps = {
    post, fields, profile, categories, tags, featured, readOnly,
    onChange: (e: Parameters<StorySaver['change']>[0]) => saver.change(e),
    onPickFeatured: pickFeatured,
    onHistory: () => setDialog('history'),
    onTrash: () => setDialog('trash'),
    checklist: readOnly ? undefined : checklist,
    onFix: fix,
  }
  const current = () => saver.currentText()

  return (
    <FixContext value={fix}>
    <div onBlur={leftBlur} className={cx(focus && 'mx-auto max-w-3xl')} style={{ '--nd-toolbar-top': `${barHeight + 4}px` } as React.CSSProperties}>
      <div ref={bar} className="sticky top-1 z-30 -mx-4 -mt-6 mb-5 flex flex-wrap items-center gap-x-3 gap-y-1 border-b border-line bg-paper/95 px-4 py-2 backdrop-blur sm:-mx-8 sm:-mt-8 sm:px-8">
        {!focus && (
          <Link to={`/p/${profile.id}/stories`} className="flex min-h-10 items-center gap-1 rounded-md pe-2 text-accent hover:bg-sunken">
            <Icon name="angle-left" /> <span className="max-sm:sr-only">Stories</span>
          </Link>
        )}
        <div aria-live="polite" className="min-w-0 flex-1">
          <SaveStatus state={save} onRetry={() => void saver.save()} />
        </div>
        <span className="text-sm whitespace-nowrap text-faint max-xl:hidden">
          {stats.words.toLocaleString()} words{stats.readingMinutes ? `, ${stats.readingMinutes} min read` : ''}
        </span>
        {assistant.menu.length > 0 && (
          <Menu
            align="end"
            trigger={(props) => (
              <button {...props} className="inline-flex min-h-10 items-center gap-1.5 rounded-md px-2.5 text-soft hover:bg-sunken hover:text-ink">
                <Icon name="magic" /> <span className="max-sm:sr-only">AI</span>
              </button>
            )}
            items={assistant.menu}
          />
        )}
        <IconButton icon="eye" label="Preview" onClick={() => setDialog('preview')} />
        {!focus && <IconButton icon="sliders" label="Story details" aria-expanded={panel} onClick={() => setPanel(true)} className="lg:hidden" />}
        <IconButton icon={focus ? 'compress' : 'expand'} label={focus ? 'Leave focus mode' : 'Focus mode'} aria-pressed={focus} onClick={() => setFocus(!focus)} />
        <Menu
          align="end"
          trigger={(props) => (
            <button {...props} aria-label="More" className="inline-grid size-10 place-items-center rounded-md text-soft hover:bg-sunken">
              <Icon name="ellipsis-v" className="text-lg" />
            </button>
          )}
          items={[
            { label: 'Save a version', hint: isMac ? '⌘S' : 'Ctrl+S', icon: 'floppy-o', onSelect: () => void saver.saveVersion().then((ok) => ok && toast({ title: 'Saved', detail: 'This version is kept in the history.' })) },
            { label: 'History', icon: 'history', onSelect: () => setDialog('history') },
            ...(host.canUseImages && !readOnly ? [{ label: 'Insert images', icon: 'picture-o', onSelect: () => void insertImages() }] : []),
            { label: 'Find and replace', icon: 'search', onSelect: () => editor.current?.openFind() },
            {
              label: 'Duplicate',
              icon: 'files-o',
              onSelect: async () => {
                await saver.save()
                const copy = await stories.duplicate(post.id)
                navigate(`/p/${profile.id}/stories/${copy.id}`)
              },
            },
          ]}
        />
        {post.status === 'trash' ? (
          <Button variant="primary" onClick={restore}>
            Restore
          </Button>
        ) : (
          <PublishControls saver={saver} post={post} fields={fields} profile={profile} categories={categories} featured={featured} />
        )}
      </div>

      <div className={cx('grid gap-8', !focus && 'lg:grid-cols-[minmax(0,1fr)_19rem]')}>
        <div className="min-w-0">
          <RescueBanner saver={saver} />
          <IssueBanner
            saver={saver}
            post={post}
            profile={profile}
            onPublishNow={() => setDialog('publishNow')}
            onNewTime={() => setDialog('newTime')}
            onImages={insertImages}
          />
          <QueueBanner saver={saver} post={post} profile={profile} />
          {readOnly && post.status !== 'trash' && post.syncIssue?.code !== 'no_edit_capability' && (
            <p className="mb-4 rounded-lg bg-sunken p-4 text-soft">Your account may read this story but not change it on this site.</p>
          )}
          <h1 ref={heading} tabIndex={-1} className="sr-only">
            {headline(fields.title)}
          </h1>
          <label htmlFor="story-headline" className="sr-only">
            Headline
          </label>
          <textarea
            id="story-headline"
            ref={title}
            dir="auto"
            lang={languageTag(fields.meta.language, fields.title)}
            rows={1}
            value={fields.title}
            readOnly={readOnly}
            placeholder="Headline"
            onChange={(e) => saver.change({ title: e.target.value.replace(/\n/g, ' ') })}
            onKeyDown={(e) => {
              if (e.key === 'Enter' && !e.nativeEvent.isComposing) {
                e.preventDefault()
                editor.current?.focus()
              }
            }}
            {...titleEvents}
            className="mb-4 block w-full resize-none overflow-hidden bg-transparent font-serif text-3xl/[1.45] font-bold text-ink placeholder:text-faint focus:outline-none sm:text-4xl/[1.45]"
          />
          {empty && <TemplateOffer onChoose={applyTemplate} />}
          <EditorGuard onRetry={() => setReopened({ round: (reopened?.round ?? 0) + 1, content: saver.currentText().content, loadKey: load.key })}>
            <StoryEditor
              key={reopened?.round ?? 0}
              ref={editor}
              content={reopened?.loadKey === load.key ? reopened.content : load.content}
              loadKey={`${post.id}:${load.key}:${reopened?.round ?? 0}`}
              onChange={() => {
                onTextChange()
                assistant.textChanged()
              }}
              host={host}
              readOnly={readOnly}
              lang={languageTag(fields.meta.language, fields.title)}
              placeholder="Write your story"
            />
          </EditorGuard>
        </div>
        {assistant.panel(!focus)}
        {!focus && !assistant.reviewOpen && (
          <aside aria-label="Story details" className="hidden self-start lg:sticky lg:top-20 lg:block lg:max-h-[calc(100vh-6rem)] lg:overflow-y-auto">
            <SidePanel {...panelProps} />
          </aside>
        )}
      </div>

      {panel && (
        <Modal label="Story details" onClose={() => setPanel(false)} className="ms-auto me-0 h-dvh max-h-none w-[22rem] max-w-[92vw] overflow-y-auto border-s border-line lg:hidden">
          <div className="flex items-center justify-between border-b border-line px-4 py-2">
            <h2 className="font-semibold">Story details</h2>
            <IconButton icon="times" label="Close details" onClick={() => setPanel(false)} />
          </div>
          <div className="px-4">
            <SidePanel {...panelProps} />
          </div>
        </Modal>
      )}

      {dialog === 'history' && <HistoryDialog saver={saver} onClose={() => setDialog(null)} />}
      {dialog === 'preview' && <PreviewDialog post={post} title={current().title} content={current().content} featured={featured} profile={profile} onClose={() => setDialog(null)} />}
      {(dialog === 'publishNow' || dialog === 'newTime') && (
        <PublishDialog
          move={dialog === 'newTime' ? scheduleMove : { id: 'publish', label: 'Publish now', status: 'publish', goesLive: true }}
          fields={{ ...fields, content: current().content }}
          profile={profile}
          categories={categories}
          featured={featured}
          scheduledAt={null}
          onClose={() => setDialog(null)}
          onConfirm={async (at) => {
            if (await submit(dialog === 'newTime' ? scheduleMove : { status: 'publish', label: 'Publish now' }, at)) setDialog(null)
          }}
        />
      )}
      {dialog === 'trash' && (
        <Modal label="Move to trash" onClose={() => setDialog(null)} className="m-auto w-[min(28rem,calc(100vw-2rem))] rounded-lg">
          <div className="p-6">
            <h2 className="font-serif text-xl font-bold">Move this story to the trash?</h2>
            <p className="mt-2 text-soft">
              {post.wpId ? 'It is also moved to the trash on the site, so readers no longer see it.' : 'It is only on this computer.'} You can restore it from the
              trash.
            </p>
            <div className="mt-5 flex justify-end gap-3">
              <Button onClick={() => setDialog(null)}>Keep it</Button>
              <Button variant="danger" data-autofocus onClick={trash}>
                Move to trash
              </Button>
            </div>
          </div>
        </Modal>
      )}
      {assistant.dialog}
      <ClashDialog saver={saver} />
      {pickerDialog}
    </div>
    </FixContext>
  )
}

/** True when the story text has no words, pictures or other blocks. */
const isBlank = (content: string) => !content.replace(/<!--[^]*?-->|<\/?p>|\s|&nbsp;/g, '')

interface FixerDeps {
  title: React.RefObject<HTMLTextAreaElement | null>
  editor: React.RefObject<EditorHandle | null>
  pickFeatured: () => Promise<void>
  setPanel: (open: boolean) => void
  focus: boolean
  setFocus: (on: boolean) => void
  closeReview: () => void
}

const panelSection: Partial<Record<FixTarget['kind'], string>> = { featuredAlt: 'featured', categories: 'categories', excerpt: 'excerpt', seo: 'seo' }

/** Waits a few frames for something to appear, such as the side panel after leaving focus mode. */
function whenShown(find: () => HTMLElement | null, then: (el: HTMLElement) => void, frames = 10) {
  const el = find()
  if (el) then(el)
  else if (frames > 0) requestAnimationFrame(() => whenShown(find, then, frames - 1))
}

const wide = () => typeof window.matchMedia !== 'function' || window.matchMedia('(min-width: 64rem)').matches

/** The checklist's Fix: takes focus to the place to fix, after the dialog that asked has closed. */
function useFixer({ title, editor, pickFeatured, setPanel, focus, setFocus, closeReview }: FixerDeps) {
  return (target: FixTarget) => {
    const section = panelSection[target.kind]
    if (!section) setPanel(false)
    // The dialog gives focus back when it closes; this runs after that.
    setTimeout(() => {
      if (section) return openSection(section)
      switch (target.kind) {
        case 'headline':
          title.current?.focus()
          title.current?.select()
          return
        case 'featured':
          return void pickFeatured()
        case 'body':
          return editor.current?.focus()
        case 'image':
        case 'link':
        case 'heading':
        case 'text':
          if (!editor.current?.reveal(target)) editor.current?.focus()
      }
    }, 0)
  }

  function openSection(name: string) {
    const inAside = () => document.querySelector<HTMLElement>(`aside[aria-label="Story details"] [data-fix="${name}"]`)
    if (wide()) {
      if (focus) setFocus(false)
      closeReview()
    } else setPanel(true)
    whenShown(
      () => (wide() ? inAside() : document.querySelector<HTMLElement>(`dialog [data-fix="${name}"]`)),
      (el) => {
        if (el instanceof HTMLDetailsElement) el.open = true
        el.scrollIntoView?.({ block: 'nearest' })
        el.querySelector<HTMLElement>('input:not([type=hidden]), textarea, select, button:not(:disabled)')?.focus()
      },
    )
  }
}
