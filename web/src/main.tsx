import './index.css'
import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { BrowserRouter } from 'react-router'
import { App } from './App'
import { applySavedTheme } from './lib/theme'
import { CrashScreen } from './shell/CrashScreen'

applySavedTheme()
const root = createRoot(document.getElementById('root')!)

async function start() {
  // DEV is false in a build, so the mock is dropped even if VITE_MOCK is set.
  if (import.meta.env.DEV && import.meta.env.VITE_MOCK === '1') {
    const { installMock, MockSite } = await import('./api/mock')
    if (location.pathname === '/mock-site') return root.render(<MockSite />)
    installMock()
  }
  root.render(
    <StrictMode>
      <CrashScreen>
        <BrowserRouter>
          <App />
        </BrowserRouter>
      </CrashScreen>
    </StrictMode>,
  )
}
void start()
