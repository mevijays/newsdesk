import { createContext, use, useId, type ComponentProps, type ReactNode } from 'react'
import { cx } from '../lib/cx'
import { Icon } from './Icon'

interface FieldIds {
  id: string
  describedBy?: string
  invalid: boolean
}
const FieldContext = createContext<FieldIds | null>(null)

interface FieldProps {
  label: ReactNode
  hint?: ReactNode
  error?: string
  children: ReactNode
  className?: string
}

/** Labels the one Input, Select or TextArea inside it and links its hint and error text. */
export function Field({ label, hint, error, children, className }: FieldProps) {
  const id = useId()
  const describedBy = cx(!!hint && `${id}-hint`, !!error && `${id}-error`) || undefined
  return (
    <div className={className}>
      <label htmlFor={id} className="mb-1.5 block font-semibold">
        {label}
      </label>
      <FieldContext value={{ id, describedBy, invalid: !!error }}>{children}</FieldContext>
      {error && (
        <p id={`${id}-error`} role="alert" className="mt-1.5 text-sm text-danger">
          <Icon name="exclamation-circle" /> {error}
        </p>
      )}
      {hint && (
        <p id={`${id}-hint`} className="mt-1.5 text-sm text-faint">
          {hint}
        </p>
      )}
    </div>
  )
}

const control =
  'block w-full min-h-10 rounded-md border bg-surface px-3 py-1.5 text-ink placeholder:text-faint disabled:opacity-55'

function useControl() {
  const field = use(FieldContext)
  return {
    id: field?.id,
    'aria-describedby': field?.describedBy,
    'aria-invalid': field?.invalid || undefined,
    border: field?.invalid ? 'border-danger' : 'border-edge',
  }
}

export function Input({ className, ...rest }: ComponentProps<'input'>) {
  const { border, ...aria } = useControl()
  return <input dir="auto" {...aria} {...rest} className={cx(control, border, className)} />
}

export function TextArea({ className, ...rest }: ComponentProps<'textarea'>) {
  const { border, ...aria } = useControl()
  return <textarea dir="auto" {...aria} {...rest} className={cx(control, border, 'py-2 text-base/7', className)} />
}

export function Select({ className, children, ...rest }: ComponentProps<'select'>) {
  const { border, ...aria } = useControl()
  return (
    <div className="relative">
      <select {...aria} {...rest} className={cx(control, border, 'appearance-none pe-9', className)}>
        {children}
      </select>
      <Icon name="angle-down" className="pointer-events-none absolute end-2.5 top-1/2 -translate-y-1/2 text-soft" />
    </div>
  )
}
