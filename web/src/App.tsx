import { lazy, Suspense, useCallback, useEffect, useState } from 'react'
import { Navigate, Route, Routes } from 'react-router'
import { api, errorText, onSessionEnded } from './api/client'
import type { Bootstrap } from './api/types'
import { HealthPage } from './health/HealthPage'
import { ReviewPage } from './review/ReviewPage'
import { MediaPage } from './media/MediaPage'
import { OutboxPage } from './outbox/OutboxPage'
import { Dashboard } from './pages/Dashboard'
import { SettingsPage, StandaloneSettings } from './pages/settings/SettingsPage'
import { NewProfile, Reconnect } from './profiles/ConnectPages'
import { ProfilePicker } from './profiles/ProfilePicker'
import { FullScreen, Loading } from './shell/FullScreen'
import { Shell } from './shell/Shell'
import { StoriesPage } from './stories/list/StoriesPage'
import { AppProvider } from './state/app'
import { UpdatesProvider } from './state/updates'
import { Button, Skeleton, ToastProvider } from './ui'

// The editor is large. Lists and the dashboard open without it.
const StoryScreen = lazy(() => import('./stories/story/StoryScreen'))
const ConflictScreen = lazy(() => import('./stories/compare/ConflictScreen'))
const later = (screen: React.ReactNode) => <Suspense fallback={<Skeleton className="h-96" />}>{screen}</Suspense>

type Phase =
  | { name: 'loading' }
  | { name: 'ready'; boot: Bootstrap }
  | { name: 'failed'; message: string }
  | { name: 'signed-out' }
  | { name: 'quit' }

export function App() {
  const [phase, setPhase] = useState<Phase>({ name: 'loading' })

  const load = useCallback(() => {
    setPhase({ name: 'loading' })
    api.bootstrap().then(
      (boot) => setPhase({ name: 'ready', boot }),
      (err) => setPhase((p) => (p.name === 'signed-out' ? p : { name: 'failed', message: errorText(err) })),
    )
  }, [])

  useEffect(() => {
    // After Quit, late answers must not replace the goodbye screen.
    const stop = onSessionEnded(() => setPhase((p) => (p.name === 'quit' ? p : { name: 'signed-out' })))
    load()
    return stop
  }, [load])

  switch (phase.name) {
    case 'loading':
      return <Loading />
    case 'signed-out':
      return (
        <FullScreen icon="lock" title="Open NewsDesk again">
          <p>This page is no longer connected to NewsDesk. Your work is safe on this computer.</p>
          <p>Open NewsDesk from your applications. It starts in a new tab, and you can close this one.</p>
        </FullScreen>
      )
    case 'failed':
      return (
        <FullScreen icon="plug" title="NewsDesk did not start" action={<Button onClick={load}>Try again</Button>}>
          <p>{phase.message}</p>
        </FullScreen>
      )
    case 'quit':
      return (
        <FullScreen icon="check" title="NewsDesk has closed">
          <p>You can close this tab. Open NewsDesk from your applications when you need it again.</p>
        </FullScreen>
      )
    case 'ready':
      return (
        <ToastProvider>
          <AppProvider boot={phase.boot} onQuit={() => setPhase({ name: 'quit' })}>
            <UpdatesProvider>
              <AppRoutes />
            </UpdatesProvider>
          </AppProvider>
        </ToastProvider>
      )
  }
}

const AppRoutes = () => (
  <Routes>
    <Route index element={<ProfilePicker />} />
    <Route path="settings" element={<StandaloneSettings />} />
    <Route path="connect" element={<NewProfile />} />
    <Route path="reconnect/:profileId" element={<Reconnect />} />
    <Route path="p/:profileId" element={<Shell />}>
      <Route index element={<Navigate to="dashboard" replace />} />
      <Route path="dashboard" element={<Dashboard />} />
      <Route path="stories" element={<StoriesPage />} />
      <Route path="stories/:storyId" element={later(<StoryScreen />)} />
      <Route path="stories/:storyId/compare" element={later(<ConflictScreen />)} />
      <Route path="review" element={<ReviewPage />} />
      <Route path="media" element={<MediaPage />} />
      <Route path="outbox" element={<OutboxPage />} />
      <Route path="health" element={<HealthPage />} />
      <Route path="settings" element={<SettingsPage />} />
      <Route path="*" element={<Navigate to="dashboard" replace />} />
    </Route>
    <Route path="*" element={<Navigate to="/" replace />} />
  </Routes>
)
