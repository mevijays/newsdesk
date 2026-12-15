import { Link } from 'react-router'
import { stories } from '../api/stories'
import type { Post, PostCounts } from '../api/types'
import { CompanionPanel } from '../companion/CompanionPanel'
import { SignedInCard } from '../health/SignedInCard'
import { SiteStatsCard } from '../health/SiteStatsCard'
import { canReview } from '../lib/abilities'
import { siteWhen, zoneName } from '../lib/siteTime'
import { langOf } from '../lib/text'
import { AbilityList } from '../profiles/AbilityList'
import { Page } from '../shell/Page'
import { NEW_STORY_KEYS, useNewStory } from '../stories/list/newStory'
import { headline, syncWords } from '../stories/words'
import { useProfile } from '../state/profile'
import { useLive } from '../state/sync'
import { Button, Card, Icon, Skeleton } from '../ui'

const tiles: { tab: string; label: string; of: (c: PostCounts) => number }[] = [
  { tab: 'draft', label: 'Drafts', of: (c) => c.status.draft ?? 0 },
  { tab: 'pending', label: 'In review', of: (c) => c.status.pending ?? 0 },
  { tab: 'future', label: 'Scheduled', of: (c) => c.status.future ?? 0 },
  { tab: 'publish', label: 'Published', of: (c) => (c.status.publish ?? 0) + (c.status.private ?? 0) },
]

export function Dashboard() {
  const profile = useProfile()
  const newStory = useNewStory()
  const base = `/p/${profile.id}/stories`
  const counts = useLive((signal) => stories.counts(profile.id, { signal }), [profile.id]).data
  const recent = useLive((signal) => stories.list(profile.id, { status: ['draft', 'pending', 'future', 'publish', 'private'], limit: 6 }, { signal }), [profile.id]).data
  const next = useLive((signal) => stories.list(profile.id, { status: ['future'], sort: 'scheduled', asc: true, limit: 4 }, { signal }), [profile.id]).data
  const attention = useLive((signal) => stories.list(profile.id, { sync: ['conflict', 'error'], limit: 5 }, { signal }), [profile.id]).data

  return (
    <Page
      title="Dashboard"
      actions={
        <Button variant="primary" icon="plus" onClick={newStory} title={`New story (${NEW_STORY_KEYS})`} aria-keyshortcuts={NEW_STORY_KEYS}>
          New story
        </Button>
      }
    >
      <h2 className="mb-2 text-sm font-semibold text-faint">On this computer</h2>
      <ul className="mb-6 grid grid-cols-2 gap-3 lg:grid-cols-4">
        {tiles.map((t) => (
          <li key={t.tab}>
            <Link to={`${base}?tab=${t.tab}`} className="block rounded-lg border border-line bg-surface p-4 hover:border-edge">
              <span className="block text-sm text-soft">{t.label}</span>
              {counts ? <span className="font-serif text-3xl/10 font-bold tabular-nums">{t.of(counts).toLocaleString()}</span> : <Skeleton className="mt-1 h-9 w-16" />}
            </Link>
          </li>
        ))}
      </ul>

      {attention && attention.items.length > 0 && (
        <section className="mb-6 rounded-lg bg-danger-wash p-5">
          <h2 className="mb-2 font-serif text-lg font-bold">
            <Icon name="exclamation-circle" className="text-danger" /> Needs your attention
          </h2>
          <ul className="space-y-1.5">
            {attention.items.map((p) => (
              <li key={p.id}>
                <Link to={`${base}/${p.id}`} dir="auto" lang={langOf(p.title)} className="font-semibold underline underline-offset-3">
                  {headline(p.title)}
                </Link>
                <span className="text-soft"> — {p.syncIssue?.title ?? syncWords[p.syncState].text}</span>
              </li>
            ))}
          </ul>
          {attention.total > attention.items.length && (
            <Link to={`${base}?tab=attention`} className="mt-2 inline-block text-accent underline underline-offset-3">
              All {attention.total}
            </Link>
          )}
        </section>
      )}

      <div className="mb-6">
        <SiteStatsCard />
      </div>

      <div className="grid items-start gap-6 xl:grid-cols-[minmax(0,3fr)_minmax(0,2fr)]">
        <div className="space-y-6">
          <Card title="Recently changed">
            <StoryList posts={recent?.items} empty="No stories yet. Start one with New story." time={(p) => siteWhen(p.updatedAt, profile)} />
            <Link to={base} className="mt-3 inline-block text-accent underline underline-offset-3">
              All stories
            </Link>
          </Card>
          <Card title="Coming up">
            <StoryList posts={next?.items} empty="Nothing is scheduled." time={(p) => (p.scheduledAt ? siteWhen(p.scheduledAt, profile) : '')} />
          </Card>
        </div>
        <div className="space-y-6">
          <SignedInCard />
          {canReview(profile.user) && (
            <Card title="Review queue">
              <p className="text-soft">
                {counts?.status.pending ? `${counts.status.pending} ${counts.status.pending === 1 ? 'story waits' : 'stories wait'} for review.` : 'Nothing waits for review.'}
              </p>
              <Link to={`/p/${profile.id}/review`} className="mt-2 inline-block text-accent underline underline-offset-3">
                Open the review queue
              </Link>
            </Card>
          )}
          <Card title="Your account here">
            <AbilityList user={profile.user} />
            <dl className="mt-5 grid grid-cols-[auto_1fr] gap-x-6 gap-y-1.5 border-t border-line pt-4">
              <dt className="text-faint">Site</dt>
              <dd dir="auto" className="wrap-anywhere">
                <a href={profile.siteUrl} target="_blank" rel="noopener noreferrer" className="text-accent underline underline-offset-3">
                  {profile.siteName || profile.siteUrl} <Icon name="external-link" />
                  <span className="sr-only">(new tab)</span>
                </a>
              </dd>
              <dt className="text-faint">Time zone</dt>
              <dd>{zoneName(profile)}</dd>
              {profile.wpVersion && (
                <>
                  <dt className="text-faint">WordPress</dt>
                  <dd>{profile.wpVersion}</dd>
                </>
              )}
            </dl>
            <Link to={`/p/${profile.id}/health`} className="mt-4 inline-block text-accent underline underline-offset-3">
              Site health: versions and updates
            </Link>
          </Card>
          {/* Without the plugin, say what it adds and how to get it; with it, one line is enough. */}
          <Card title="NewsDesk plugin">
            <CompanionPanel profile={profile} />
          </Card>
        </div>
      </div>
    </Page>
  )
}

function StoryList({ posts, empty, time }: { posts?: Post[]; empty: string; time: (p: Post) => string }) {
  const profile = useProfile()
  if (!posts) return <Skeleton className="h-32" />
  if (!posts.length) return <p className="text-soft">{empty}</p>
  return (
    <ul className="divide-y divide-line">
      {posts.map((p) => (
        <li key={p.id} className="flex items-baseline justify-between gap-3 py-2">
          <Link to={`/p/${profile.id}/stories/${p.id}`} dir="auto" lang={langOf(p.title)} className="min-w-0 truncate font-semibold hover:underline">
            {headline(p.title)}
          </Link>
          <span className="shrink-0 text-sm text-faint">{time(p)}</span>
        </li>
      ))}
    </ul>
  )
}
