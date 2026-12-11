import type { SiteUser } from '../api/types'
import { useProfile } from '../state/profile'
import { Avatar, StatusDot } from '../ui'
import { byPresence, presence } from './words'

/** People with a WordPress login session, online ones first. */
export function UsersList({ users, limit }: { users: SiteUser[]; limit?: number }) {
  const profile = useProfile()
  const shown = byPresence(users).slice(0, limit)
  if (!users.length) return <p className="text-soft">Nobody is signed in to the site right now.</p>
  return (
    <ul className="divide-y divide-line">
      {shown.map((u) => {
        const p = presence(u, profile)
        return (
          <li key={u.id} className="flex items-center gap-3 py-2">
            <Avatar name={u.displayName} src={u.avatarUrl} size="sm" />
            <div className="min-w-0 flex-1">
              <p dir="auto" className="truncate font-semibold">
                {u.displayName}
              </p>
              <StatusDot tone={p.online ? 'ok' : 'neutral'}>
                {p.text}
                {u.sessions > 1 && `, on ${u.sessions} devices`}
              </StatusDot>
            </div>
          </li>
        )
      })}
    </ul>
  )
}
