import type { ComponentProps } from 'react'
import { cx } from '../lib/cx'
import { Icon, Spinner } from './Icon'

type Variant = 'primary' | 'secondary' | 'ghost' | 'danger'
type Size = 'sm' | 'md' | 'lg'

const variants: Record<Variant, string> = {
  primary: 'bg-accent text-on-accent hover:bg-accent-strong',
  secondary: 'border border-edge bg-surface text-ink hover:bg-sunken',
  ghost: 'text-ink hover:bg-sunken',
  danger: 'bg-danger text-on-danger hover:bg-danger-strong',
}
const sizes: Record<Size, string> = {
  sm: 'min-h-8 px-3 text-sm',
  md: 'min-h-10 px-4',
  lg: 'min-h-12 px-6 text-base',
}

/** For links that should look like buttons. */
export const buttonClass = (variant: Variant = 'secondary', size: Size = 'md') =>
  cx(
    'inline-flex items-center justify-center gap-2 rounded-md py-1 text-center font-semibold transition-colors',
    'disabled:opacity-55 disabled:pointer-events-none',
    variants[variant],
    sizes[size],
  )

export interface ButtonProps extends ComponentProps<'button'> {
  variant?: Variant
  size?: Size
  icon?: string
  /** Shows a spinner and ignores clicks, but keeps focus. */
  busy?: boolean
}

export function Button({ variant, size, icon, busy, className, children, onClick, type = 'button', ...rest }: ButtonProps) {
  return (
    <button
      {...rest}
      type={busy ? 'button' : type}
      aria-disabled={busy || undefined}
      aria-busy={busy || undefined}
      onClick={busy ? undefined : onClick}
      className={cx(buttonClass(variant, size), className)}
    >
      {busy ? <Spinner /> : icon && <Icon name={icon} />}
      {children}
    </button>
  )
}

export interface IconButtonProps extends Omit<ComponentProps<'button'>, 'children'> {
  icon: string
  /** Read by screen readers and shown as a tooltip. */
  label: string
}

export function IconButton({ icon, label, className, type = 'button', ...rest }: IconButtonProps) {
  return (
    <button
      {...rest}
      type={type}
      aria-label={label}
      title={label}
      className={cx(
        'inline-grid size-10 shrink-0 place-items-center rounded-md text-soft transition-colors hover:bg-sunken hover:text-ink',
        className,
      )}
    >
      <Icon name={icon} className="text-lg" />
    </button>
  )
}
