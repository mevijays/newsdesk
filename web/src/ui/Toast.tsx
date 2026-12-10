import { createContext, use, useCallback, useEffect, useRef, useState, type ReactNode } from 'react'
import { cx } from '../lib/cx'
import { IconButton } from './Button'
import { Icon } from './Icon'

type Tone = 'ok' | 'warn' | 'danger'
export interface ToastOptions {
  title: string
  detail?: string
  tone?: Tone
}
type ToastEntry = ToastOptions & { id: number }

const ToastContext = createContext<(t: ToastOptions) => void>(() => {})
export const useToast = () => use(ToastContext)

const looks: Record<Tone, { icon: string; text: string }> = {
  ok: { icon: 'check-circle', text: 'text-ok' },
  warn: { icon: 'exclamation-triangle', text: 'text-warn' },
  danger: { icon: 'exclamation-circle', text: 'text-danger' },
}

export function ToastProvider({ children }: { children: ReactNode }) {
  const [toasts, setToasts] = useState<ToastEntry[]>([])
  const nextId = useRef(0)
  const push = useCallback((t: ToastOptions) => setToasts((all) => [...all.slice(-3), { ...t, id: nextId.current++ }]), [])
  const dismiss = useCallback((id: number) => setToasts((all) => all.filter((t) => t.id !== id)), [])
  return (
    <ToastContext value={push}>
      {children}
      {/* Always mounted: screen readers only announce changes inside a region they already know. */}
      <div
        role="region"
        aria-label="Messages"
        aria-live="polite"
        className="pointer-events-none fixed inset-x-4 bottom-4 z-40 flex flex-col items-end gap-2"
      >
        {toasts.map((t) => (
          <ToastCard key={t.id} toast={t} onDismiss={dismiss} />
        ))}
      </div>
    </ToastContext>
  )
}

function ToastCard({ toast, onDismiss }: { toast: ToastEntry; onDismiss: (id: number) => void }) {
  const { id, title, detail, tone = 'ok' } = toast
  const [held, setHeld] = useState(false)
  useEffect(() => {
    // Problems stay until the user has read them.
    if (tone !== 'ok' || held) return
    const t = setTimeout(() => onDismiss(id), 6000)
    return () => clearTimeout(t)
  }, [tone, held, id, onDismiss])
  const look = looks[tone]
  return (
    <div
      onPointerEnter={() => setHeld(true)}
      onPointerLeave={() => setHeld(false)}
      onFocus={() => setHeld(true)}
      onBlur={() => setHeld(false)}
      className="pointer-events-auto flex w-full max-w-sm items-start gap-2.5 rounded-lg border border-line bg-surface p-3 ps-4 shadow-float"
    >
      <Icon name={look.icon} className={cx('mt-1', look.text)} />
      <div className="min-w-0 flex-1">
        <p className="font-semibold">{title}</p>
        {detail && <p className="text-sm text-soft">{detail}</p>}
      </div>
      <IconButton icon="times" label="Dismiss" onClick={() => onDismiss(id)} className="-my-1.5 -me-1.5" />
    </div>
  )
}
