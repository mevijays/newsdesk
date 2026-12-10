import { Link } from 'react-router'
import { useHeading } from '../../lib/hooks'
import { FrontPage } from '../../shell/FrontPage'
import { Page } from '../../shell/Page'
import { Icon } from '../../ui'
import { AppSettings } from './AppSettings'
import { ProfileSettings } from './ProfileSettings'

export const SettingsPage = () => (
  <Page title="Settings">
    <div className="max-w-3xl space-y-6">
      <ProfileSettings />
      <AppSettings />
    </div>
  </Page>
)

/** The settings that do not need an open profile, reached from the first screen. */
export function StandaloneSettings() {
  const heading = useHeading<HTMLHeadingElement>('Settings')
  return (
    <FrontPage narrow>
      <Link to="/" className="text-accent hover:underline">
        <Icon name="angle-left" /> All profiles
      </Link>
      <h1 ref={heading} tabIndex={-1} className="mt-2 mb-6 font-serif text-3xl/10 font-bold">
        Settings
      </h1>
      <div className="space-y-6">
        <AppSettings />
      </div>
    </FrontPage>
  )
}
