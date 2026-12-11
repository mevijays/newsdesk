import { NavLink, useNavigate } from 'react-router'
import { pendingStories } from '../review/api'
import { isReviewing } from '../review/logic'
import { can, canReview } from '../lib/abilities'
import { cx } from '../lib/cx'
import { siteAddress } from '../lib/text'
import { useApp } from '../state/app'
import { useProfile } from '../state/profile'
import { useLive, useSync } from '../state/sync'
import { Avatar, Icon, IconButton, Menu } from '../ui'
import { Wordmark } from './FrontPage'

const sections = [
  { path: 'dashboard', label: 'Dashboard', icon: 'tachometer' },
  { path: 'stories', label: 'Stories', icon: 'file-text-o' },
  { path: 'review', label: 'Review queue', icon: 'check-square-o' },
  { path: 'media', label: 'Media', icon: 'picture-o' },
  { path: 'outbox', label: 'Outbox', icon: 'paper-plane-o' },
  { path: 'health', label: 'Site health', icon: 'heartbeat' },
  { path: 'settings', label: 'Settings', icon: 'cog' },
]

interface Props {
  collapsed?: boolean
  onToggle?: () => void
  /** Set when shown as a drawer. */
  onClose?: () => void
}

export function Sidebar({ collapsed, onToggle, onClose }: Props) {
  const profile = useProfile()
  const reviewer = canReview(profile.user)
  // Those who cannot approve follow what they sent instead.
  const visible = sections.flatMap((s) =>
    s.path !== 'review' ? [s] : reviewer ? [s] : can(profile.user, 'edit_posts') ? [{ ...s, path: 'review?show=sent', label: 'Sent for review' }] : [],
  )
  const { status } = useSync()
  const waiting = useLive(
    async (signal) => (reviewer ? (await pendingStories(profile.id, { signal })).filter((p) => isReviewing(profile.user, p)).length : 0),
    [profile.id, reviewer],
  ).data
  const badges: Record<string, { n: number; label: string; tone: string } | undefined> = {
    review: waiting ? { n: waiting, label: 'waiting for review', tone: 'bg-accent text-on-accent' } : undefined,
    stories: status?.attention ? { n: status.attention, label: 'need your attention', tone: 'bg-danger text-on-danger' } : undefined,
    outbox: status?.queued ? { n: status.queued, label: 'waiting to be sent', tone: 'bg-sunken text-soft' } : undefined,
  }
  return (
    <div className="flex h-full flex-col gap-4 p-3">
      <div className="flex min-h-10 items-center justify-between">
        {!collapsed && <Wordmark className="ps-2 text-2xl/8" />}
        {onClose && <IconButton icon="times" label="Close navigation" onClick={onClose} />}
        {onToggle && (
          <IconButton
            icon={collapsed ? 'angle-double-right' : 'angle-double-left'}
            label={collapsed ? 'Expand sidebar' : 'Collapse sidebar'}
            aria-expanded={!collapsed}
            onClick={onToggle}
          />
        )}
      </div>
      <ProfileSwitcher collapsed={collapsed} />
      <nav aria-label="Main" className="-mx-1 flex-1 overflow-y-auto p-1">
        <ul className="space-y-0.5">
          {visible.map((s) => (
            <li key={s.path} className={s.path === 'settings' ? 'mt-3 border-t border-line pt-3' : undefined}>
              <NavLink
                to={`/p/${profile.id}/${s.path}`}
                title={collapsed ? s.label : undefined}
                className={({ isActive }) =>
                  cx(
                    'flex min-h-10 items-center gap-3 rounded-md px-3 transition-colors',
                    isActive ? 'bg-accent-wash font-semibold text-accent' : 'text-soft hover:bg-sunken hover:text-ink',
                  )
                }
              >
                <span className="relative">
                  <Icon name={s.icon} />
                  {collapsed && badges[s.path] && <span aria-hidden="true" className="absolute -end-1 -top-1 size-2 rounded-full bg-danger" />}
                </span>
                <span className={collapsed ? 'sr-only' : 'flex-1'}>{s.label}</span>
                {badges[s.path] && (
                  <span className={cx('rounded-full px-2 text-xs/5 font-semibold', badges[s.path]!.tone, collapsed && 'sr-only')}>
                    {badges[s.path]!.n}
                    <span className="sr-only"> {badges[s.path]!.label}</span>
                  </span>
                )}
              </NavLink>
            </li>
          ))}
        </ul>
      </nav>
    </div>
  )
}

function ProfileSwitcher({ collapsed }: { collapsed?: boolean }) {
  const profile = useProfile()
  const { profiles, openProfile } = useApp()
  const navigate = useNavigate()
  const others = profiles.filter((p) => p.id !== profile.id)
  return (
    <Menu
      trigger={(props) => (
        <button
          {...props}
          aria-label={`Switch profile. Now open: ${profile.label}`}
          title={collapsed ? profile.label : undefined}
          className={cx(
            'flex w-full items-center gap-2.5 rounded-md text-start hover:bg-sunken',
            collapsed ? 'justify-center py-1' : 'border border-line bg-surface p-2',
          )}
        >
          <Avatar name={profile.label} color={profile.color} size="sm" square />
          {!collapsed && (
            <>
              <span className="min-w-0 flex-1">
                <span dir="auto" className="block truncate font-semibold">
                  {profile.label}
                </span>
                <span className="block truncate text-sm/5 text-faint">{siteAddress(profile.siteUrl)}</span>
              </span>
              <Icon name="sort" className="text-faint" />
            </>
          )}
        </button>
      )}
      items={[
        ...others.map((p) => ({
          label: p.label,
          hint: p.status === 'needs_reconnect' ? 'Needs reconnecting' : siteAddress(p.siteUrl),
          icon: <Avatar name={p.label} color={p.color} size="sm" square />,
          onSelect: () => void openProfile(p.id),
        })),
        { label: 'All profiles', icon: 'th-large', divider: others.length > 0, onSelect: () => navigate('/') },
        { label: 'Create profile', icon: 'plus', onSelect: () => navigate('/connect') },
      ]}
    />
  )
}
