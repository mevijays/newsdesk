import { useEffect, useState } from 'react'
import { Link } from 'react-router'
import type { Profile } from '../api/types'
import { safeColor } from '../lib/colors'
import { useHeading } from '../lib/hooks'
import { siteAddress, whenUsed } from '../lib/text'
import { FrontPage } from '../shell/FrontPage'
import { UpdateNotice } from '../shell/UpdateNotice'
import { useApp } from '../state/app'
import { Avatar, Badge, Button, buttonClass, Icon } from '../ui'

export function ProfilePicker() {
  const { profiles, reloadProfiles, askToQuit, version } = useApp()

  // Another tab may have added a profile, for example the one that returns from the approval page.
  useEffect(() => {
    const reload = () => void reloadProfiles().catch(() => {})
    reload()
    window.addEventListener('focus', reload)
    return () => window.removeEventListener('focus', reload)
  }, [reloadProfiles])

  return (
    <FrontPage
      footer={
        <>
          <Link to="/settings" className="hover:text-ink hover:underline">
            <Icon name="cog" /> Settings
          </Link>
          <button type="button" onClick={askToQuit} className="hover:text-ink hover:underline">
            <Icon name="power-off" /> Quit NewsDesk
          </button>
          <span className="ms-auto text-faint">Version {version}</span>
        </>
      }
    >
      <UpdateNotice className="-mt-4 mb-8 rounded-md border" />
      {profiles.length ? <Profiles profiles={profiles} /> : <Welcome />}
    </FrontPage>
  )
}

function Welcome() {
  const heading = useHeading<HTMLHeadingElement>('Welcome')
  return (
    <div className="grid gap-10 md:grid-cols-[3fr_2fr] md:gap-12">
      <div>
        <h1 ref={heading} tabIndex={-1} className="font-serif text-4xl/12 font-bold text-balance sm:text-5xl/15">
          Connect your news site to get started
        </h1>
        <p className="mt-5 mb-8 max-w-prose text-lg/8 text-soft">
          NewsDesk keeps your work on this computer and sends it to your WordPress site when you say so. A profile holds one site and
          your account on it.
        </p>
        <Link to="/connect" className={buttonClass('primary', 'lg')}>
          <Icon name="plus" /> Create profile
        </Link>
      </div>
      <div className="self-start border-line md:border-s md:ps-8">
        <h2 className="mb-3 font-serif text-lg/7 font-bold">What you need</h2>
        <ul className="space-y-3 text-soft">
          <li className="flex gap-3">
            <Icon name="globe" className="mt-1 text-accent" /> The address of your site
          </li>
          <li className="flex gap-3">
            <Icon name="user-o" className="mt-1 text-accent" /> Your usual sign-in for that site
          </li>
          <li className="flex gap-3">
            <Icon name="wifi" className="mt-1 text-accent" /> An internet connection while you connect
          </li>
        </ul>
      </div>
    </div>
  )
}

function Profiles({ profiles }: { profiles: Profile[] }) {
  const heading = useHeading<HTMLHeadingElement>('Profiles')
  return (
    <>
      <div className="mb-6 flex flex-wrap items-center justify-between gap-4">
        <h1 ref={heading} tabIndex={-1} className="font-serif text-3xl/10 font-bold">
          Where are you working today?
        </h1>
        <Link to="/connect" className={buttonClass('secondary')}>
          <Icon name="plus" /> Create profile
        </Link>
      </div>
      <ul className="grid gap-5 sm:grid-cols-2">
        {profiles.map((p) => (
          <ProfileCard key={p.id} profile={p} />
        ))}
      </ul>
    </>
  )
}

function ProfileCard({ profile }: { profile: Profile }) {
  const { openProfile } = useApp()
  const [busy, setBusy] = useState(false)
  const { user, label, siteName } = profile
  const open = async () => {
    setBusy(true)
    await openProfile(profile.id)
    setBusy(false)
  }
  return (
    <li
      className="flex flex-col rounded-lg border border-t-6 border-line bg-surface p-5"
      style={{ borderTopColor: safeColor(profile.color) }}
    >
      <h2 dir="auto" className="font-serif text-2xl/9 font-bold wrap-anywhere">
        {label}
      </h2>
      <p className="text-soft wrap-anywhere">
        {siteName && siteName !== label && <span dir="auto">{siteName}, </span>}
        {siteAddress(profile.siteUrl)}
      </p>
      <div className="my-5 flex items-center gap-3">
        <Avatar name={user.displayName || user.username} src={user.avatarUrl} />
        <p className="min-w-0">
          <span dir="auto" className="block truncate">
            {user.displayName || user.username}
          </span>
          <span className="block text-sm text-faint">
            {profile.lastUsedAt ? `Last used ${whenUsed(profile.lastUsedAt)}` : 'Not opened yet'}
          </span>
        </p>
      </div>
      <div className="mt-auto flex flex-wrap items-center gap-3">
        <Button variant="primary" busy={busy} onClick={open} aria-label={`Open ${label}`}>
          Open
        </Button>
        {profile.status === 'needs_reconnect' && (
          <>
            <Link to={`/reconnect/${profile.id}`} className={buttonClass('secondary')} aria-label={`Reconnect ${label}`}>
              Reconnect
            </Link>
            <span className="ms-auto">
              <Badge tone="warn" icon="exclamation-triangle">
                Signed out
              </Badge>
            </span>
          </>
        )}
      </div>
    </li>
  )
}
