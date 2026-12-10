import { createContext, use, useCallback, useEffect, useState, type ReactNode } from 'react'
import { useNavigate } from 'react-router'
import { api, ApiError, errorText, type SettingsPatch } from '../api/client'
import type { Bootstrap, Profile, Settings } from '../api/types'
import { applyTheme } from '../lib/theme'
import { Button, Dialog, useToast } from '../ui'

interface AppState {
  version: string
  profiles: Profile[]
  settings: Settings
  /** Profiles whose site did not answer the last refresh. */
  unreachable: Record<string, boolean>
  saveProfile: (p: Profile) => void
  dropProfile: (id: string) => void
  reloadProfiles: () => Promise<void>
  /** Makes the profile active and goes to its dashboard. */
  openProfile: (id: string) => Promise<void>
  /** Re-reads the account from the site. Resolves to the error, if any, after updating state. */
  refreshProfile: (id: string) => Promise<ApiError | null>
  changeSettings: (patch: SettingsPatch) => Promise<void>
  askToQuit: () => void
}

const AppContext = createContext<AppState | null>(null)

export function useApp(): AppState {
  const app = use(AppContext)
  if (!app) throw new Error('useApp needs AppProvider')
  return app
}

const pick = <T extends object>(from: T, keys: string[]) =>
  Object.fromEntries(keys.map((k) => [k, from[k as keyof T]])) as Partial<T>

interface Props {
  boot: Bootstrap
  onQuit: () => void
  children: ReactNode
}

export function AppProvider({ boot, onQuit, children }: Props) {
  const [profiles, setProfiles] = useState(boot.profiles ?? [])
  const [settings, setSettings] = useState(boot.settings)
  const [unreachable, setUnreachable] = useState<Record<string, boolean>>({})
  const [quitting, setQuitting] = useState(false)
  const navigate = useNavigate()
  const toast = useToast()

  useEffect(() => applyTheme(settings.theme), [settings.theme])

  const saveProfile = useCallback(
    (p: Profile) =>
      setProfiles((all) => (all.some((x) => x.id === p.id) ? all.map((x) => (x.id === p.id ? p : x)) : [p, ...all])),
    [],
  )
  const dropProfile = useCallback((id: string) => setProfiles((all) => all.filter((p) => p.id !== id)), [])
  const reloadProfiles = useCallback(() => api.listProfiles().then(setProfiles), [])

  const openProfile = async (id: string) => {
    try {
      saveProfile(await api.activateProfile(id))
      setSettings((s) => ({ ...s, activeProfileId: id }))
      navigate(`/p/${id}/dashboard`)
    } catch (err) {
      toast({ tone: 'danger', title: 'The profile did not open', detail: errorText(err) })
    }
  }

  const refreshProfile = useCallback(
    async (id: string) => {
      try {
        const p = await api.refreshProfile(id)
        saveProfile(p)
        setUnreachable((u) => ({ ...u, [id]: false }))
        // The service answers 200 here, with the new status in the profile.
        return p.status === 'needs_reconnect'
          ? new ApiError(200, 'needs_reconnect', 'The site no longer accepts this sign-in. Reconnect to continue.')
          : null
      } catch (err) {
        const e = err instanceof ApiError ? err : new ApiError(0, 'internal', errorText(err))
        if (e.code === 'offline') setUnreachable((u) => ({ ...u, [id]: true }))
        return e
      }
    },
    [saveProfile],
  )

  const changeSettings = async (patch: SettingsPatch) => {
    const keys = Object.keys(patch)
    const before = pick(settings, keys)
    setSettings((s) => ({ ...s, ...patch }))
    try {
      const saved = await api.updateSettings(patch)
      // Only these keys, so a slow answer cannot undo a later change.
      setSettings((s) => ({ ...s, ...pick(saved, keys) }))
    } catch (err) {
      setSettings((s) => ({ ...s, ...before }))
      toast({ tone: 'danger', title: 'The setting was not saved', detail: errorText(err) })
    }
  }

  return (
    <AppContext
      value={{
        version: boot.version,
        profiles,
        settings,
        unreachable,
        saveProfile,
        dropProfile,
        reloadProfiles,
        openProfile,
        refreshProfile,
        changeSettings,
        askToQuit: () => setQuitting(true),
      }}
    >
      {children}
      {quitting && <QuitDialog onClose={() => setQuitting(false)} onQuit={onQuit} />}
    </AppContext>
  )
}

function QuitDialog({ onClose, onQuit }: { onClose: () => void; onQuit: () => void }) {
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const quit = async () => {
    setBusy(true)
    try {
      await api.quit()
      onQuit()
    } catch (err) {
      setBusy(false)
      setError(errorText(err))
    }
  }
  return (
    <Dialog
      title="Quit NewsDesk?"
      onClose={onClose}
      footer={
        <>
          <Button onClick={onClose}>Keep it open</Button>
          <Button data-autofocus variant="primary" busy={busy} onClick={quit}>
            Quit NewsDesk
          </Button>
        </>
      }
    >
      <p className="text-soft">
        NewsDesk stops running on this computer. Your profiles and settings are saved for next time.
      </p>
      {error && (
        <p role="alert" className="mt-3 text-danger">
          {error}
        </p>
      )}
    </Dialog>
  )
}
