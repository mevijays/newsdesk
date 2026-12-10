import { useEffect, useRef, useState, useSyncExternalStore } from 'react'

/** Whether this computer has a network connection. It says nothing about a particular site. */
export const useOnline = () =>
  useSyncExternalStore(
    (notify) => {
      window.addEventListener('online', notify)
      window.addEventListener('offline', notify)
      return () => {
        window.removeEventListener('online', notify)
        window.removeEventListener('offline', notify)
      }
    },
    () => navigator.onLine,
  )

/** Sets the tab title and moves focus to the heading, so a new page or step is announced. */
export function useHeading<T extends HTMLElement>(title: string) {
  const ref = useRef<T>(null)
  useEffect(() => {
    document.title = `${title} · NewsDesk`
    // A field with autoFocus on the new screen keeps it.
    if (!(document.activeElement instanceof HTMLInputElement)) ref.current?.focus({ preventScroll: true })
  }, [title])
  return ref
}

/** A boolean kept in this browser, for layout preferences only. */
export function useStoredFlag(key: string) {
  const [value, setValue] = useState(() => localStorage.getItem(key) === '1')
  const set = (next: boolean) => {
    localStorage.setItem(key, next ? '1' : '0')
    setValue(next)
  }
  return [value, set] as const
}

/** True once ms have passed since mount. */
export function useElapsed(ms: number) {
  const [done, setDone] = useState(false)
  useEffect(() => {
    const t = setTimeout(() => setDone(true), ms)
    return () => clearTimeout(t)
  }, [ms])
  return done
}
