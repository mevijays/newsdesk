import { Link } from 'react-router'
import { useProfile } from '../state/profile'
import { Card } from '../ui'
import { siteData } from './api'
import { UsersList } from './UsersList'
import { useSiteData } from './useSiteData'

const EVERY_MINUTE = 60_000

/** A small "signed in now" card for the dashboard. Hidden when the site cannot tell. */
export function SignedInCard() {
  const profile = useProfile()
  const users = useSiteData((_, signal) => siteData.users(profile.id, { signal }), [profile.id], EVERY_MINUTE)
  if (!users.data || users.error) return null
  const online = users.data.filter((u) => u.lastSeen && Date.now() - new Date(u.lastSeen).getTime() <= 5 * 60_000).length
  return (
    <Card title="Signed in now">
      <p className="mb-2 text-sm text-faint" aria-live="polite">
        {users.data.length} signed in, {online} online now
      </p>
      <UsersList users={users.data} limit={5} />
      <Link to={`/p/${profile.id}/health`} className="mt-3 inline-block text-accent underline underline-offset-3">
        Site health
      </Link>
    </Card>
  )
}
