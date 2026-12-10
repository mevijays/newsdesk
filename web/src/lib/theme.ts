import type { Settings } from '../api/types'

const KEY = 'newsdesk.theme'

export function applyTheme(theme: Settings['theme']) {
  const root = document.documentElement
  if (theme === 'system') delete root.dataset.theme
  else root.dataset.theme = theme
  localStorage.setItem(KEY, theme)
}

/** Uses the last known theme before settings arrive, to avoid a flash. */
export function applySavedTheme() {
  const saved = localStorage.getItem(KEY)
  if (saved === 'light' || saved === 'dark') document.documentElement.dataset.theme = saved
}
