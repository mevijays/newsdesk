import { useId, useState } from 'react'
import { errorText } from '../api/client'
import type { SiteStats } from '../api/types'
import { formatSite, zoneName } from '../lib/siteTime'
import { useProfile } from '../state/profile'
import { Button, Card, Icon, Skeleton } from '../ui'
import { PERIODS, siteData, type Period } from './api'
import { BarChart } from './BarChart'
import { useSiteData } from './useSiteData'
import { asOf, dayLabel, isOffline, isStale, totalLabels } from './words'

const PERIOD_KEY = 'newsdesk.statsDays'

function savedPeriod(): Period {
  const n = Number(localStorage.getItem(PERIOD_KEY))
  return PERIODS.includes(n as Period) ? (n as Period) : 30
}

/** The site's own totals and charts, for the dashboard. Shown from the stored copy when offline. */
export function SiteStatsCard() {
  const profile = useProfile()
  const [days, setDays] = useState<Period>(savedPeriod)
  const stats = useSiteData((refresh, signal) => siteData.stats(profile.id, days, refresh, { signal }), [profile.id, days])
  const choose = (d: Period) => {
    localStorage.setItem(PERIOD_KEY, String(d))
    setDays(d)
  }
  const st = stats.data

  return (
    <Card>
      <div className="mb-4 flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 className="font-serif text-lg/7 font-bold">On the site</h2>
          {st && (
            <p className="text-sm text-faint" title={formatSite(st.takenAt, profile, 'full')}>
              {asOf(st.takenAt, profile)}
            </p>
          )}
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <PeriodSwitch value={days} onChange={choose} />
          <Button size="sm" icon="refresh" busy={stats.refreshing} onClick={stats.refresh}>
            Refresh
          </Button>
        </div>
      </div>
      <StatsBody stats={st} loading={stats.loading} error={stats.error} />
    </Card>
  )
}

function StatsBody({ stats, loading, error }: { stats?: SiteStats; loading: boolean; error: unknown }) {
  const profile = useProfile()
  if (loading) return <Skeleton className="h-64" />
  if (!stats) {
    return (
      <p className="text-soft" role="status">
        {isOffline(error)
          ? 'The site is not answering, and NewsDesk has not read its figures yet. They appear here once the site answers.'
          : errorText(error)}
      </p>
    )
  }
  const notes = stats.issues ?? []
  const leaders = (list: SiteStats['perAuthor']) => list.slice(0, 10).map((c) => ({ label: c.name, value: c.count }))
  const period = `the last ${stats.days} days`
  return (
    <div className="space-y-6">
      {error != null && !isStale(notes) && (
        <p role="status" className="text-sm text-warn">
          <Icon name="exclamation-triangle" /> {errorText(error)} These are the figures from before.
        </p>
      )}
      {notes.length > 0 && (
        <ul className="space-y-1 text-sm" aria-label="Notes about these figures">
          {notes.map((i) => (
            <li key={i.code + i.title} className="text-soft">
              <Icon name={isStale([i]) ? 'plug' : 'info-circle'} className="text-faint" /> <strong className="font-semibold text-ink">{i.title}.</strong> {i.detail}
            </li>
          ))}
        </ul>
      )}
      <dl className="grid grid-cols-2 gap-3 sm:grid-cols-5" aria-label="All-time totals on the site">
        {totalLabels.map(([status, label]) => (
          <div key={status} className="rounded-md bg-sunken px-3 py-2">
            <dt className="text-sm text-soft">{label}</dt>
            <dd className="text-2xl font-bold tabular-nums">{stats.totals?.[status] != null ? stats.totals[status].toLocaleString() : <span className="text-base font-normal text-faint">Not shown</span>}</dd>
          </div>
        ))}
      </dl>
      {stats.partial && (
        <p className="text-sm text-warn">
          <Icon name="exclamation-triangle" /> The site published more stories than NewsDesk counts at once, so the charts leave out the oldest days. Choose a shorter period to see
          every story.
        </p>
      )}
      <BarChart
        caption={`Stories published per day, ${period}`}
        labelHeading="Day"
        bars={stats.perDay.map((d) => ({ label: dayLabel(d.day, stats.days), value: d.count }))}
        empty={`No stories were published in ${period}.`}
      />
      <div className="grid gap-6 xl:grid-cols-2">
        <BarChart caption="Published by author, top 10" labelHeading="Author" bars={leaders(stats.perAuthor)} horizontal empty="No stories in this period." />
        <BarChart caption="Published by category, top 10" labelHeading="Category" bars={leaders(stats.perCategory)} horizontal empty="No stories in this period." />
      </div>
      <p className="text-sm text-faint">Days follow the site’s clock ({zoneName(profile)}). Totals count every story on the site, not only those on this computer.</p>
    </div>
  )
}

function PeriodSwitch({ value, onChange }: { value: Period; onChange: (d: Period) => void }) {
  const name = useId()
  return (
    <fieldset className="flex rounded-md border border-edge p-0.5">
      <legend className="sr-only">Period</legend>
      {PERIODS.map((d) => (
        <label key={d} className="cursor-pointer rounded-sm px-2.5 py-1 text-sm font-semibold has-checked:bg-accent has-checked:text-on-accent has-focus-visible:outline-2 has-focus-visible:outline-accent">
          <input type="radio" name={name} value={d} checked={value === d} onChange={() => onChange(d)} className="sr-only" />
          {d} days
        </label>
      ))}
    </fieldset>
  )
}
