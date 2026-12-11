import type { RemoteUser } from '../api/types'
import { abilities } from '../lib/abilities'
import { Icon } from '../ui'

/** hasCompanion: the site has the NewsDesk plugin; undefined when not known here. */
export const AbilityList = ({ user, hasCompanion }: { user: RemoteUser; hasCompanion?: boolean }) => (
  <ul className="space-y-1.5">
    {abilities(user, { hasCompanion }).map((a) => (
      <li key={a.id} className="flex gap-2">
        <Icon name={a.allowed ? 'check' : 'ban'} className={a.allowed ? 'mt-1 text-ok' : 'mt-1 text-warn'} />
        {a.text}
      </li>
    ))}
  </ul>
)
