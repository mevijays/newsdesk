import { useState, type ReactNode } from 'react'
import type { Issue } from '../api/types'
import { cx } from '../lib/cx'
import { safeColor } from '../lib/colors'
import { initials } from '../lib/text'
import { Icon } from './Icon'

type Tone = 'neutral' | 'ok' | 'warn' | 'danger'

const badge: Record<Tone, string> = {
  neutral: 'bg-sunken text-soft',
  ok: 'bg-ok-wash text-ok',
  warn: 'bg-warn-wash text-warn',
  danger: 'bg-danger-wash text-danger',
}

export const Badge = ({ tone = 'neutral', icon, children }: { tone?: Tone; icon?: string; children: ReactNode }) => (
  <span className={cx('inline-flex items-center gap-1 rounded-sm px-2 py-0.5 text-sm font-semibold', badge[tone])}>
    {icon && <Icon name={icon} />}
    {children}
  </span>
)

const dot: Record<Tone, string> = { neutral: 'bg-faint', ok: 'bg-ok', warn: 'bg-warn', danger: 'bg-danger' }

/** The text carries the meaning; the colour only repeats it. */
export const StatusDot = ({ tone, children }: { tone: Tone; children: ReactNode }) => (
  <span className="inline-flex items-center gap-2 text-sm">
    <span aria-hidden="true" className={cx('size-2.5 shrink-0 rounded-full', dot[tone])} />
    <span>{children}</span>
  </span>
)

interface CardProps {
  title?: string
  children: ReactNode
  className?: string
}

export const Card = ({ title, children, className }: CardProps) => (
  <section className={cx('rounded-lg border border-line bg-surface p-5 sm:p-6', className)}>
    {title && <h2 className="mb-4 font-serif text-lg/7 font-bold">{title}</h2>}
    {children}
  </section>
)

interface EmptyStateProps {
  icon: string
  title: string
  children?: ReactNode
  action?: ReactNode
}

export const EmptyState = ({ icon, title, children, action }: EmptyStateProps) => (
  <div className="rounded-lg border border-dashed border-edge px-6 py-12 sm:px-10">
    <Icon name={icon} className="mb-4 text-3xl text-faint" />
    <h2 className="font-serif text-xl/8 font-bold">{title}</h2>
    {children && <div className="mt-1 max-w-prose text-soft">{children}</div>}
    {action && <div className="mt-5">{action}</div>}
  </div>
)

export function IssueCard({ issue, children }: { issue: Issue; children?: ReactNode }) {
  const bad = issue.severity === 'error'
  return (
    <section className={cx('rounded-lg p-4 sm:p-5', bad ? 'bg-danger-wash' : 'bg-warn-wash')}>
      <div className="flex gap-3">
        <Icon
          name={bad ? 'exclamation-circle' : 'exclamation-triangle'}
          className={cx('mt-1 text-lg', bad ? 'text-danger' : 'text-warn')}
        />
        <div className="min-w-0 flex-1">
          <h2 className="font-semibold">
            <span className="sr-only">{bad ? 'Problem: ' : 'Warning: '}</span>
            {issue.title}
          </h2>
          {issue.detail && <p className="mt-1 text-soft">{issue.detail}</p>}
          {issue.fix && (
            <p className="mt-3 whitespace-pre-line">
              <strong className="block text-sm">How to fix it</strong>
              {issue.fix}
            </p>
          )}
          {children}
        </div>
      </div>
    </section>
  )
}

interface AvatarProps {
  name: string
  src?: string
  color?: string
  size?: 'sm' | 'md' | 'lg'
  square?: boolean
}

const avatarSize = { sm: 'size-8 text-xs', md: 'size-10 text-sm', lg: 'size-14 text-lg' }

export function Avatar({ name, src, color, size = 'md', square }: AvatarProps) {
  const [failed, setFailed] = useState(false)
  // Loading a picture from another host, usually Gravatar, would tell it when the app is used, and fails offline.
  const local = src && URL.canParse(src, location.href) && new URL(src, location.href).origin === location.origin
  const shape = cx('shrink-0 overflow-hidden', avatarSize[size], square ? 'rounded-md' : 'rounded-full')
  if (local && !failed) return <img src={src} alt="" className={shape} onError={() => setFailed(true)} />
  return (
    <span
      aria-hidden="true"
      className={cx('grid place-items-center font-semibold', shape, color ? 'text-white' : 'bg-accent-wash text-accent')}
      style={color ? { backgroundColor: safeColor(color) } : undefined}
    >
      {initials(name)}
    </span>
  )
}
