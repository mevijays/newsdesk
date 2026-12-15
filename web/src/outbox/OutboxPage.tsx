import { useState } from 'react'
import { Link } from 'react-router'
import { errorText } from '../api/client'
import { stories, sync } from '../api/stories'
import type { OutboxEntry, Post } from '../api/types'
import { useOnline } from '../lib/hooks'
import { siteWhen } from '../lib/siteTime'
import { langOf } from '../lib/text'
import { Page } from '../shell/Page'
import { useProfile } from '../state/profile'
import { useLive, useSync } from '../state/sync'
import { Badge, Button, Card, EmptyState, Icon, Skeleton, useToast } from '../ui'
import { headline, statusText } from '../stories/words'

/** What is waiting for the site, what is being sent, and what needs the writer. */
export function OutboxPage() {
  const profile = useProfile()
  const online = useOnline()
  const { status } = useSync()
  const outbox = useLive((signal) => sync.outbox(profile.id, { signal }), [profile.id])
  const attention = useLive((signal) => stories.list(profile.id, { sync: ['conflict', 'error'], limit: 100 }, { signal }), [profile.id])

  if (!outbox.data || !attention.data)
    return (
      <Page title="Outbox">
        <Skeleton className="h-48" />
      </Page>
    )
  const entries = outbox.data
  const needs = attention.data.items
  const blockedOnly = entries.filter((e) => e.state === 'blocked' && !needs.some((p) => p.id === e.postId))
  const running = entries.filter((e) => e.state === 'running')
  const waiting = entries.filter((e) => e.state === 'queued')
  const reachable = online && status?.online !== false

  return (
    <Page title="Outbox">
      {!reachable && (
        <p className="mb-5 rounded-lg bg-warn-wash p-4">
          <Icon name="wifi" className="me-1 text-warn" /> The site is not answering. Everything here waits safely and goes out when it answers again.
        </p>
      )}
      {!entries.length && !needs.length ? (
        <EmptyState icon="paper-plane-o" title="Nothing is waiting">
          Stories you publish, schedule or submit wait here until the site has them. Right now everything has been sent.
        </EmptyState>
      ) : (
        <div className="space-y-6">
          {(needs.length > 0 || blockedOnly.length > 0) && (
            <Card title="Needs you">
              <ul className="divide-y divide-line">
                {needs.map((p) => (
                  <Row key={p.id} post={p} />
                ))}
                {blockedOnly.map((e) => (
                  <Row key={e.id} entry={e} post={e.post} />
                ))}
              </ul>
            </Card>
          )}
          {running.length > 0 && (
            <Card title="Being sent now">
              <ul className="divide-y divide-line">
                {running.map((e) => (
                  <Row key={e.id} entry={e} post={e.post} />
                ))}
              </ul>
            </Card>
          )}
          {waiting.length > 0 && (
            <Card title="Waiting">
              <ul className="divide-y divide-line">
                {waiting.map((e) => (
                  <Row key={e.id} entry={e} post={e.post} />
                ))}
              </ul>
            </Card>
          )}
        </div>
      )}
    </Page>
  )
}

function Row({ entry, post }: { entry?: OutboxEntry; post: Post | null }) {
  const profile = useProfile()
  const toast = useToast()
  const { poke } = useSync()
  const [busy, setBusy] = useState<string | null>(null)
  const id = post?.id ?? entry?.postId ?? ''
  const run = (name: string, work: () => Promise<unknown>, done: string) => async () => {
    setBusy(name)
    try {
      await work()
      poke()
      toast({ title: done })
    } catch (err) {
      toast({ tone: 'danger', title: 'That did not work', detail: errorText(err) })
    }
    setBusy(null)
  }
  const problem = post?.syncIssue?.title || entry?.lastError
  return (
    <li className="flex flex-wrap items-start justify-between gap-3 py-3">
      <div className="min-w-0">
        {post ? (
          <Link to={`/p/${profile.id}/stories/${id}`} dir="auto" lang={langOf(post.title)} className="font-serif text-lg/7 font-semibold hover:underline">
            {headline(post.title)}
          </Link>
        ) : (
          <p className="font-semibold">A story removed from this computer</p>
        )}
        <p className="mt-0.5 flex flex-wrap items-center gap-x-3 text-sm text-soft">
          {post && <Badge>{statusText(post)}</Badge>}
          {entry?.action === 'trash_post' && <span>Moving to the site’s trash</span>}
          {entry?.state === 'queued' && <span>Next try {siteWhen(entry.nextAttemptAt, profile)}</span>}
          {entry && entry.attempts > 0 && <span>{entry.attempts} tries so far</span>}
        </p>
        {problem && <p className="mt-1 text-sm text-danger">{problem}</p>}
      </div>
      <div className="flex flex-wrap gap-2">
        {post?.syncState === 'conflict' ? (
          <Link to={`/p/${profile.id}/stories/${id}/compare`} className="rounded-md bg-accent px-3 py-1.5 text-sm font-semibold text-on-accent">
            Compare versions
          </Link>
        ) : (
          entry?.state !== 'running' && (
            <Button size="sm" variant={problem ? 'primary' : 'secondary'} busy={busy === 'retry'} onClick={run('retry', () => stories.retry(id), 'Sending now')}>
              {problem ? 'Try again' : 'Send now'}
            </Button>
          )
        )}
        {entry && entry.state !== 'running' && post && (
          <Button size="sm" busy={busy === 'cancel'} onClick={run('cancel', () => stories.cancel(id), 'Taken back')}>
            Take back
          </Button>
        )}
        {post && (
          <Link to={`/p/${profile.id}/stories/${id}`} className="inline-flex min-h-8 items-center px-2 text-sm text-accent underline underline-offset-3">
            Open story
          </Link>
        )}
      </div>
    </li>
  )
}
