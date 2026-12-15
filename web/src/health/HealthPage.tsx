import type { ReactNode } from 'react'
import { ApiError, errorText } from '../api/client'
import type { Issue, SiteComponent, SiteHealth, SiteUser } from '../api/types'
import { formatSite } from '../lib/siteTime'
import { Page } from '../shell/Page'
import { useProfile } from '../state/profile'
import { Badge, Button, buttonClass, Card, EmptyState, Icon, IssueCard, Skeleton } from '../ui'
import { COMPANION_ZIP, siteData } from './api'
import { UsersList } from './UsersList'
import { useSiteData } from './useSiteData'
import { asOf, isOffline, isStale } from './words'

const EVERY_MINUTE = 60_000

/** The site's software, its updates and who is signed in. */
export function HealthPage() {
  const profile = useProfile()
  const health = useSiteData((refresh, signal) => siteData.health(profile.id, refresh, { signal }), [profile.id])
  const users = useSiteData((_, signal) => siteData.users(profile.id, { signal }), [profile.id], EVERY_MINUTE)
  const refresh = () => {
    health.refresh()
    users.refresh()
  }
  const h = health.data

  return (
    <Page
      title="Site health"
      actions={
        <Button icon="refresh" busy={health.refreshing} onClick={refresh} disabled={health.loading}>
          Refresh
        </Button>
      }
    >
      {health.loading ? (
        <div className="space-y-6">
          <Skeleton className="h-40" />
          <Skeleton className="h-64" />
        </div>
      ) : !h ? (
        <NotRead error={health.error} />
      ) : (
        <div className="space-y-6">
          <p className="text-soft">
            <span title={formatSite(h.takenAt, profile, 'full')}>{asOf(h.takenAt, profile)}</span>,{' '}
            {h.source === 'companion' ? 'read through the NewsDesk plugin.' : 'read from WordPress.'}
          </p>
          {health.error != null && !isStale(h.issues) && (
            <p role="status" className="text-warn">
              <Icon name="exclamation-triangle" /> {errorText(health.error)} This is what NewsDesk read before.
            </p>
          )}
          <Summary h={h} />
          <Notes h={h} />
          <div className="grid items-start gap-6 xl:grid-cols-[minmax(0,3fr)_minmax(0,2fr)]">
            <div className="space-y-6">
              <Components title="Plugins" items={h.plugins} updatesKnown={h.updatesKnown} />
              <Components title="Themes" items={h.themes} updatesKnown={h.updatesKnown} />
            </div>
            <SignedIn users={users.data} error={users.error} loading={users.loading} />
          </div>
        </div>
      )}
    </Page>
  )
}

function NotRead({ error }: { error: unknown }) {
  if (isOffline(error))
    return (
      <EmptyState icon="plug" title="Site health needs the site once">
        The site is not answering, and NewsDesk has not read its software yet. Check the internet connection, then press Refresh. After that, the last
        reading is shown even offline.
      </EmptyState>
    )
  if (error instanceof ApiError && error.issue) return <IssueCard issue={error.issue} />
  return <p className="text-soft">{errorText(error)}</p>
}

const updatesOf = (h: SiteHealth) => [...(h.plugins ?? []), ...(h.themes ?? [])].filter((c) => c.update).length + (h.wpUpdate ? 1 : 0)

function Summary({ h }: { h: SiteHealth }) {
  const coreKnown = !!h.wpVersion && h.updatesKnown
  const updates = updatesOf(h)
  const active = h.themes?.find((t) => t.active)
  return (
    <Card title="Software">
      <dl className="grid gap-x-8 gap-y-4 sm:grid-cols-2 lg:grid-cols-4">
        <Fact label="WordPress">
          {h.wpVersion || 'Not known'}{' '}
          {h.wpUpdate ? (
            <Badge tone="warn" icon="arrow-circle-up">
              {h.wpUpdate} available
            </Badge>
          ) : coreKnown ? (
            <Badge tone="ok" icon="check">
              Up to date
            </Badge>
          ) : null}
        </Fact>
        <Fact label="PHP">{h.phpVersion || 'Not known'}</Fact>
        <Fact label="Plugins">
          {h.plugins ? `${h.plugins.length} installed, ${h.plugins.filter((p) => p.active).length} active` : 'Shown to administrators'}
        </Fact>
        <Fact label="Theme">
          <span dir="auto">{active ? `${active.name} ${active.version}` : 'Not known'}</span>
          {h.themes && h.themes.length > 1 && <span className="text-soft">, {h.themes.length - 1} more installed</span>}
        </Fact>
      </dl>
      <p className="mt-5 border-t border-line pt-4">
        {updates > 0 ? (
          <Badge tone="warn" icon="arrow-circle-up">
            {updates === 1 ? '1 update available' : `${updates} updates available`}
          </Badge>
        ) : h.updatesKnown ? (
          <Badge tone="ok" icon="check">
            No updates waiting
          </Badge>
        ) : (
          <Badge icon="question-circle">Updates not fully known</Badge>
        )}
        {updates > 0 && <span className="ms-2 text-sm text-soft">An administrator installs them in WordPress under Dashboard &gt; Updates, after a backup.</span>}
      </p>
    </Card>
  )
}

function Fact({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div>
      <dt className="text-sm text-faint">{label}</dt>
      <dd className="mt-0.5 font-semibold">{children}</dd>
    </div>
  )
}

/** What could not be read, and why. Everything the NewsDesk plugin would add is said once. */
function Notes({ h }: { h: SiteHealth }) {
  const issues = h.issues ?? []
  const needsPlugin = h.source !== 'companion' ? issues.filter((i) => i.code === 'no_companion') : []
  const others = issues.filter((i) => !needsPlugin.includes(i))
  if (!issues.length) return null
  return (
    <div className="space-y-4">
      {others.map((i) => (
        <IssueCard key={i.code + i.title} issue={i} />
      ))}
      {needsPlugin.length > 0 && <PluginOffer issues={needsPlugin} />}
    </div>
  )
}

function PluginOffer({ issues }: { issues: Issue[] }) {
  return (
    <section className="rounded-lg border border-line bg-accent-wash p-4 sm:p-5">
      <h2 className="font-semibold">
        <Icon name="puzzle-piece" className="text-accent" /> More with the NewsDesk plugin
      </h2>
      <ul className="mt-2 list-disc space-y-1 ps-5">
        {issues.map((i) => (
          <li key={i.title}>
            <strong className="font-semibold">{i.title}.</strong> <span className="text-soft">{i.detail}</span>
          </li>
        ))}
      </ul>
      <p className="mt-3 text-soft">
        The free NewsDesk plugin adds this. An administrator installs it in WordPress under Plugins &gt; Add New Plugin &gt; Upload Plugin. NewsDesk works
        without it.
      </p>
      <a href={COMPANION_ZIP} download className={`${buttonClass('secondary', 'sm')} mt-3`}>
        <Icon name="download" /> Download the NewsDesk plugin
      </a>
    </section>
  )
}

function Components({ title, items, updatesKnown }: { title: string; items: SiteComponent[] | null; updatesKnown: boolean }) {
  if (!items) return null
  return (
    <Card title={`${title} (${items.length})`}>
      {items.length === 0 ? (
        <p className="text-soft">None.</p>
      ) : (
        <div className="overflow-x-auto">
          <table className="w-full">
            <caption className="sr-only">{title}, active first</caption>
            <thead>
              <tr className="border-b border-line text-sm text-faint">
                <th scope="col" className="py-2 pe-4 text-start font-normal">
                  Name
                </th>
                <th scope="col" className="py-2 pe-4 text-start font-normal">
                  Version
                </th>
                <th scope="col" className="py-2 pe-4 text-start font-normal">
                  Status
                </th>
                <th scope="col" className="py-2 text-start font-normal">
                  Update
                </th>
              </tr>
            </thead>
            <tbody>
              {items.map((c) => (
                <tr key={c.slug} className="border-b border-line last:border-0">
                  <th scope="row" dir="auto" className="py-2 pe-4 text-start font-semibold">
                    {c.name}
                  </th>
                  <td className="py-2 pe-4 tabular-nums">{c.version || '—'}</td>
                  <td className="py-2 pe-4">{c.active ? 'Active' : <span className="text-soft">Inactive</span>}</td>
                  <td className="py-2">
                    {c.update ? (
                      <Badge tone="warn">{c.update} available</Badge>
                    ) : (c.updateKnown ?? updatesKnown) ? (
                      <span className="text-soft">Up to date</span>
                    ) : (
                      <span className="text-faint">Not known</span>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </Card>
  )
}

function SignedIn({ users, error, loading }: { users?: SiteUser[]; error: unknown; loading: boolean }) {
  let body: ReactNode
  if (loading) body = <Skeleton className="h-24" />
  else if (users && !error) body = <UsersList users={users} />
  else if (error instanceof ApiError && error.code === 'no_companion') body = <p className="text-soft">WordPress itself does not tell apps who is signed in. The NewsDesk plugin adds this.</p>
  else if (error instanceof ApiError && error.code === 'not_permitted')
    body = <p className="text-soft">The NewsDesk plugin shows this only to accounts that may manage users, usually administrators.</p>
  else if (isOffline(error)) body = <p className="text-soft">Who is signed in can be seen only while the site answers.</p>
  else body = <p className="text-soft">{errorText(error)}</p>
  return <Card title="Signed in now">{body}</Card>
}
