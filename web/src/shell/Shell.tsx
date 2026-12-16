import { useCallback, useEffect, useState } from 'react'
import { Link, Navigate, Outlet, useLocation, useNavigate, useParams } from 'react-router'
import { safeColor } from '../lib/colors'
import { useOnline, useStoredFlag } from '../lib/hooks'
import { siteAddress } from '../lib/text'
import { NewStoryProvider, useNewStory } from '../stories/list/newStory'
import { useApp } from '../state/app'
import { ProfileContext } from '../state/profile'
import { SyncProvider } from '../state/sync'
import { Avatar, buttonClass, Icon, IconButton, Menu, Modal } from '../ui'
import { ShortcutsDialog, useShortcutsKey } from './KeyboardHelp'
import { FocusContext } from './layout'
import { Sidebar } from './Sidebar'
import { SyncIndicator } from './SyncIndicator'
import { UnsavedNotice } from './UnsavedNotice'
import { UpdateNotice } from './UpdateNotice'

export function Shell() {
  const { profileId = '' } = useParams()
  const { profiles, refreshProfile } = useApp()
  const profile = profiles.find((p) => p.id === profileId)
  const [collapsed, setCollapsed] = useStoredFlag('newsdesk.sidebar.collapsed')
  const [drawerAt, setDrawerAt] = useState<string | null>(null)
  const [focus, setFocus] = useState(false)
  const [shortcuts, setShortcuts] = useState(false)
  useShortcutsKey(useCallback(() => setShortcuts(true), []))
  const { key, pathname } = useLocation()
  const online = useOnline()
  const known = !!profile
  // Focus mode belongs to one story screen.
  useEffect(() => setFocus(false), [pathname])

  // Picks up changed permissions and finds out whether the site answers. Failures show in the top bar.
  useEffect(() => {
    if (known && online) void refreshProfile(profileId)
  }, [known, online, profileId, refreshProfile])

  if (!profile) return <Navigate to="/" replace />
  return (
    <ProfileContext value={profile}>
      <SyncProvider key={profile.id} profileId={profile.id}>
      <FocusContext value={{ focus, setFocus }}>
      <NewStoryProvider>
      <NewStoryShortcut />
      {shortcuts && <ShortcutsDialog onClose={() => setShortcuts(false)} />}
      <div className="flex min-h-screen flex-col">
        {/* Stays in view while scrolling, so nobody works on the wrong site. */}
        <div aria-hidden="true" className="sticky top-0 z-20 h-1" style={{ backgroundColor: safeColor(profile.color) }} />
        <a href="#content" className="sr-only focus:not-sr-only focus:fixed focus:start-3 focus:top-3 focus:z-50 focus:bg-surface focus:p-3">
          Skip to content
        </a>
        <div className="flex flex-1">
          <aside
            aria-label="Sidebar"
            className={`sticky top-1 hidden h-[calc(100vh-0.25rem)] shrink-0 border-e border-line transition-[width] ${focus ? '' : 'md:block'} ${collapsed ? 'w-17' : 'w-62'}`}
          >
            <Sidebar collapsed={collapsed} onToggle={() => setCollapsed(!collapsed)} />
          </aside>
          {/* Tied to one history entry, so following a link closes the drawer. */}
          {drawerAt === key && (
            <Modal
              label="Navigation"
              onClose={() => setDrawerAt(null)}
              className="m-0 h-dvh max-h-none w-72 max-w-[85vw] border-e border-line md:hidden"
            >
              <Sidebar onClose={() => setDrawerAt(null)} />
            </Modal>
          )}
          <div className="flex min-w-0 flex-1 flex-col">
            {!focus && <TopBar onMenu={() => setDrawerAt(key)} onShortcuts={() => setShortcuts(true)} />}
            {!focus && <UpdateNotice />}
            <UnsavedNotice />
            {profile.status === 'needs_reconnect' && (
              <div className="flex flex-wrap items-center justify-between gap-3 bg-warn-wash px-4 py-3 sm:px-8">
                <p>
                  <Icon name="exclamation-triangle" className="me-1 text-warn" />
                  <strong>{siteAddress(profile.siteUrl)}</strong> no longer accepts this sign-in. Reconnect to send or receive stories.
                </p>
                <Link to={`/reconnect/${profile.id}`} className={buttonClass('secondary', 'sm')}>
                  Reconnect
                </Link>
              </div>
            )}
            <main id="content" tabIndex={-1} className="w-full max-w-6xl flex-1 px-4 py-6 outline-none sm:px-8 sm:py-8">
              <Outlet />
            </main>
          </div>
        </div>
      </div>
      </NewStoryProvider>
      </FocusContext>
      </SyncProvider>
    </ProfileContext>
  )
}

function TopBar({ onMenu, onShortcuts }: { onMenu: () => void; onShortcuts: () => void }) {
  const { profileId = '' } = useParams()
  const { profiles, askToQuit } = useApp()
  const navigate = useNavigate()
  const { user } = profiles.find((p) => p.id === profileId)!
  const name = user.displayName || user.username
  return (
    <header className="flex min-h-14 items-center gap-3 border-b border-line px-4 sm:px-8">
      <IconButton icon="bars" label="Open navigation" onClick={onMenu} className="-ms-2 md:hidden" />
      <SyncIndicator />
      <Menu
        align="end"
        className="ms-auto"
        trigger={(props) => (
          <button {...props} className="flex min-h-10 items-center gap-2 rounded-md px-2 hover:bg-sunken">
            <Avatar name={name} src={user.avatarUrl} size="sm" />
            <span dir="auto" className="max-w-40 truncate max-sm:sr-only">
              {name}
            </span>
            <Icon name="angle-down" className="text-faint" />
          </button>
        )}
        items={[
          { label: 'Settings', icon: 'cog', onSelect: () => navigate(`/p/${profileId}/settings`) },
          { label: 'All profiles', icon: 'th-large', onSelect: () => navigate('/') },
          { label: 'Keyboard shortcuts', icon: 'keyboard-o', hint: '?', onSelect: onShortcuts },
          { label: 'Quit NewsDesk', icon: 'power-off', divider: true, onSelect: askToQuit },
        ]}
      />
    </header>
  )
}

/** Alt+N starts a new story anywhere except while typing. */
function NewStoryShortcut() {
  const start = useNewStory()
  useEffect(() => {
    const key = (e: KeyboardEvent) => {
      const typing = e.target instanceof HTMLElement && e.target.closest('input, textarea, select, [contenteditable="true"]')
      if (e.altKey && !e.ctrlKey && !e.metaKey && e.code === 'KeyN' && !typing) {
        e.preventDefault()
        start()
      }
    }
    document.addEventListener('keydown', key)
    return () => document.removeEventListener('keydown', key)
  }, [start])
  return null
}
