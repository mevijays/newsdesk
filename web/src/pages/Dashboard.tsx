import { AbilityList } from '../profiles/AbilityList'
import { Page } from '../shell/Page'
import { useProfile } from '../state/profile'
import { Card, EmptyState, Icon } from '../ui'

export function Dashboard() {
  const profile = useProfile()
  const zone = profile.timezone || `UTC${profile.gmtOffset < 0 ? '−' : '+'}${Math.abs(profile.gmtOffset)}`
  return (
    <Page title="Dashboard">
      <div className="grid items-start gap-6 lg:grid-cols-[3fr_2fr]">
        <EmptyState icon="bar-chart" title="Story figures are coming in a later version">
          You will see drafts, stories in review, scheduled and published stories here, taken from your own site.
        </EmptyState>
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
            <dd>{zone}</dd>
            {profile.wpVersion && (
              <>
                <dt className="text-faint">WordPress</dt>
                <dd>{profile.wpVersion}</dd>
              </>
            )}
          </dl>
        </Card>
      </div>
    </Page>
  )
}
