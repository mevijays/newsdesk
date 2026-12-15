import { useEffect, useState } from 'react'
import { Link, useSearchParams } from 'react-router'
import { stories } from '../../api/stories'
import { can } from '../../lib/abilities'
import { cx } from '../../lib/cx'
import { Page } from '../../shell/Page'
import { useProfile } from '../../state/profile'
import { useLive } from '../../state/sync'
import { Button, EmptyState, Field, Icon, Input, Select, Skeleton } from '../../ui'
import { listRescues } from '../rescue'
import { categoryTree, useTerms } from '../terms'
import { headline } from '../words'
import { FindOnSite } from './FindOnSite'
import { NEW_STORY_KEYS, useNewStory } from './newStory'
import { PAGE_SIZE, readView, sorts, tabCount, tabs, toQuery, writeView, type ListView } from './query'
import { StoryRow } from './StoryRow'

export function StoriesPage() {
  const profile = useProfile()
  const [params, setParams] = useSearchParams()
  const view = readView(params)
  const [typed, setTyped] = useState(view.search)
  const [finding, setFinding] = useState(false)
  const newStory = useNewStory()
  const categories = categoryTree(useTerms('category'))
  const counts = useLive((signal) => stories.counts(profile.id, { signal }), [profile.id]).data
  const list = useLive((signal) => stories.list(profile.id, toQuery(view, profile.user.id), { signal }), [profile.id, view])

  const go = (change: Partial<ListView>) => setParams(writeView({ ...view, page: 1, ...change }), { replace: 'search' in change })

  // Searching is instant: the stories are on this computer.
  useEffect(() => {
    if (typed === view.search) return
    const t = setTimeout(() => go({ search: typed }), 150)
    return () => clearTimeout(t)
  })

  const total = list.data?.total ?? 0
  const pages = Math.ceil(total / PAGE_SIZE)
  const filtered = !!(view.search || view.mine || view.category)

  return (
    <Page
      title="Stories"
      actions={
        <div className="flex flex-wrap gap-2">
          <Button icon="search" onClick={() => setFinding(true)}>
            Find on site
          </Button>
          <Button variant="primary" icon="plus" onClick={newStory} aria-keyshortcuts={NEW_STORY_KEYS} title={`New story (${NEW_STORY_KEYS})`}>
            New story
          </Button>
        </div>
      }
    >
      <Rescues />
      <nav aria-label="Story lists" className="-mx-1 mb-4 flex gap-1 overflow-x-auto px-1 pb-1 [scrollbar-width:thin]">
        {tabs.map((t) => {
          const n = tabCount(t.id, counts)
          if (t.id === 'attention' && !n) return null
          const current = view.tab === t.id
          return (
            <Link
              key={t.id}
              to={`?${writeView({ ...view, tab: t.id, page: 1, sort: readView(new URLSearchParams(`tab=${t.id}`)).sort })}`}
              aria-current={current ? 'page' : undefined}
              className={cx(
                'flex min-h-10 shrink-0 items-center gap-2 rounded-md px-3 whitespace-nowrap',
                current ? 'bg-accent-wash font-semibold text-accent' : 'text-soft hover:bg-sunken hover:text-ink',
                t.id === 'attention' && !current && 'text-danger',
              )}
            >
              {t.id === 'attention' && <Icon name="exclamation-circle" />}
              {t.label}
              {n !== undefined && <span className="text-sm font-normal tabular-nums">{n.toLocaleString()}</span>}
            </Link>
          )
        })}
      </nav>

      <div className="mb-2 grid gap-3 sm:grid-cols-3 xl:grid-cols-[2fr_1fr_1fr_1fr]">
        <Field label={<span className="sr-only">Search stories</span>} className="sm:col-span-3 xl:col-span-1">
          <Input type="search" placeholder="Search headlines, text and tags" value={typed} onChange={(e) => setTyped(e.target.value)} />
        </Field>
        {can(profile.user, 'edit_others_posts') ? (
          <Field label={<span className="sr-only">Whose stories</span>}>
            <Select value={view.mine ? 'mine' : 'all'} onChange={(e) => go({ mine: e.target.value === 'mine' })}>
              <option value="all">Everyone’s stories</option>
              <option value="mine">Only mine</option>
            </Select>
          </Field>
        ) : (
          <span className="max-sm:hidden" />
        )}
        <Field label={<span className="sr-only">Category</span>}>
          <Select value={view.category} onChange={(e) => go({ category: Number(e.target.value) })}>
            <option value={0}>All categories</option>
            {categories.map(({ term, depth }) => (
              <option key={term.wpId} value={term.wpId}>
                {' '.repeat(depth)}
                {term.name}
              </option>
            ))}
          </Select>
        </Field>
        <Field label={<span className="sr-only">Order</span>}>
          <Select value={view.sort} onChange={(e) => go({ sort: e.target.value as ListView['sort'] })}>
            {sorts.map((s) => (
              <option key={s.id} value={s.id}>
                {s.label}
              </option>
            ))}
          </Select>
        </Field>
      </div>

      <p role="status" className="mb-1 text-sm text-faint">
        {list.data && (total ? `${total.toLocaleString()} ${total === 1 ? 'story' : 'stories'}` : '')}
      </p>

      {!list.data ? (
        <div aria-hidden="true" className="space-y-3">
          {[1, 2, 3, 4].map((i) => (
            <Skeleton key={i} className="h-16" />
          ))}
        </div>
      ) : !list.data.items.length ? (
        <Empty view={view} filtered={filtered} onNew={newStory} onFind={() => setFinding(true)} onClear={() => (setTyped(''), go({ search: '', mine: false, category: 0 }))} />
      ) : (
        <ul aria-busy={list.loading} className={cx('border-t border-line transition-opacity', list.loading && 'opacity-70')}>
          {list.data.items.map((p) => (
            <StoryRow key={p.id} post={p} profile={profile} onChanged={list.reload} />
          ))}
        </ul>
      )}

      {pages > 1 && (
        <nav aria-label="Pages" className="mt-5 flex items-center justify-between gap-3">
          <Link
            to={`?${writeView({ ...view, page: view.page - 1 })}`}
            aria-disabled={view.page <= 1}
            className={cx('rounded-md px-3 py-2 text-accent hover:bg-sunken', view.page <= 1 && 'pointer-events-none opacity-40')}
          >
            <Icon name="angle-left" /> Newer
          </Link>
          <span className="text-sm text-soft">
            {((view.page - 1) * PAGE_SIZE + 1).toLocaleString()}–{Math.min(view.page * PAGE_SIZE, total).toLocaleString()} of {total.toLocaleString()}
          </span>
          <Link
            to={`?${writeView({ ...view, page: view.page + 1 })}`}
            aria-disabled={view.page >= pages}
            className={cx('rounded-md px-3 py-2 text-accent hover:bg-sunken', view.page >= pages && 'pointer-events-none opacity-40')}
          >
            Older <Icon name="angle-right" />
          </Link>
        </nav>
      )}
      {finding && <FindOnSite onClose={() => setFinding(false)} />}
    </Page>
  )
}

const emptyTexts: Record<ListView['tab'], [string, string]> = {
  all: ['No stories yet', 'Start a new story. It is saved on this computer as you type, even offline.'],
  draft: ['No drafts', 'Stories you have not sent for review or published wait here.'],
  pending: ['Nothing is waiting for review', 'Stories submitted for review appear here until an editor publishes them.'],
  future: ['Nothing is scheduled', 'Choose Schedule in a story to publish it at a set time. WordPress publishes it even when this computer is off.'],
  publish: ['Nothing published yet', 'Published stories from this computer and from the site appear here.'],
  trash: ['The trash is empty', 'Stories you move to the trash wait here, so you can bring them back.'],
  attention: ['Nothing needs you', 'Stories that could not be sent, or were changed on both sides, appear here.'],
}

function Empty({ view, filtered, onNew, onFind, onClear }: { view: ListView; filtered: boolean; onNew: () => void; onFind: () => void; onClear: () => void }) {
  if (filtered)
    return (
      <EmptyState
        icon="search"
        title="No story matches"
        action={
          <div className="flex flex-wrap gap-3">
            <Button onClick={onClear}>Clear search and filters</Button>
            <Button icon="globe" onClick={onFind}>
              Search the site instead
            </Button>
          </div>
        }
      >
        Only stories on this computer are searched here. Older stories may still be on the site.
      </EmptyState>
    )
  const [title, text] = emptyTexts[view.tab]
  return (
    <EmptyState
      icon={view.tab === 'trash' ? 'trash-o' : view.tab === 'attention' ? 'check' : 'file-text-o'}
      title={title}
      action={
        view.tab === 'all' || view.tab === 'draft' ? (
          <Button variant="primary" icon="plus" onClick={onNew}>
            New story
          </Button>
        ) : undefined
      }
    >
      {text}
    </EmptyState>
  )
}

/** Text kept in this browser because NewsDesk could not store it. Opening the story offers it. */
function Rescues() {
  const profile = useProfile()
  const kept = listRescues({ profileId: profile.id })
  if (!kept.length) return null
  const seen = [...new Map(kept.map((r) => [r.postId, r])).values()]
  return (
    <div className="mb-5 rounded-lg bg-warn-wash p-4">
      <p className="font-semibold">
        <Icon name="life-ring" className="me-1 text-warn" /> Text that could not be saved was kept in this browser
      </p>
      <ul className="mt-1 list-inside list-disc">
        {seen.map((r) => (
          <li key={r.postId}>
            <Link to={`/p/${profile.id}/stories/${r.postId}`} dir="auto" className="underline underline-offset-3">
              {headline(r.headline)}
            </Link>
          </li>
        ))}
      </ul>
      <p className="mt-1 text-sm text-soft">Open the story to look at it and keep it.</p>
    </div>
  )
}
