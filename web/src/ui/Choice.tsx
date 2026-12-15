import { useId, type ReactNode } from 'react'
import { cx } from '../lib/cx'

interface SwitchProps {
  label: string
  hint?: ReactNode
  checked: boolean
  onChange: (checked: boolean) => void
}

export function Switch({ label, hint, checked, onChange }: SwitchProps) {
  const id = useId()
  return (
    <div className="flex items-start justify-between gap-6">
      <div>
        <label htmlFor={id} className="cursor-pointer font-semibold">
          {label}
        </label>
        {hint && (
          <p id={`${id}-hint`} className="mt-0.5 text-sm text-faint">
            {hint}
          </p>
        )}
      </div>
      <span className="relative mt-0.5 inline-flex h-6 w-11 shrink-0">
        <input
          id={id}
          type="checkbox"
          role="switch"
          checked={checked}
          aria-describedby={hint ? `${id}-hint` : undefined}
          onChange={(e) => onChange(e.target.checked)}
          className="peer h-full w-full cursor-pointer appearance-none rounded-full border border-edge bg-sunken transition-colors checked:border-accent checked:bg-accent"
        />
        <span className="pointer-events-none absolute start-1 top-1 size-4 rounded-full bg-edge transition-transform peer-checked:translate-x-5 peer-checked:bg-on-accent" />
      </span>
    </div>
  )
}

export interface Choice<T extends string> {
  value: T
  label: ReactNode
  hint?: string
}

interface RadioGroupProps<T extends string> {
  legend: string
  options: readonly Choice<T>[]
  value: T
  onChange: (value: T) => void
  inline?: boolean
  /** The chosen option takes focus when a dialog opens (data-autofocus). */
  autoFocus?: boolean
}

export function RadioGroup<T extends string>({ legend, options, value, onChange, inline, autoFocus }: RadioGroupProps<T>) {
  const name = useId()
  return (
    <fieldset>
      <legend className="mb-2 font-semibold">{legend}</legend>
      <div className={cx('flex gap-2', inline ? 'flex-wrap' : 'flex-col')}>
        {options.map((o) => (
          <label
            key={o.value}
            className="flex items-start gap-2.5 rounded-md border border-line px-3 py-2 hover:bg-sunken has-checked:border-accent has-checked:bg-accent-wash"
          >
            <input
              type="radio"
              name={name}
              value={o.value}
              checked={o.value === value}
              data-autofocus={(autoFocus && o.value === value) || undefined}
              onChange={() => onChange(o.value)}
              className="mt-1 size-4 shrink-0 accent-accent"
            />
            <span>
              {o.label}
              {o.hint && <span className="block text-sm text-soft">{o.hint}</span>}
            </span>
          </label>
        ))}
      </div>
    </fieldset>
  )
}

export function ColorPicker({
  legend,
  colors,
  value,
  onChange,
}: {
  legend: string
  colors: readonly { name: string; value: string }[]
  value: string
  onChange: (value: string) => void
}) {
  const name = useId()
  return (
    <fieldset>
      <legend className="mb-2 font-semibold">{legend}</legend>
      <div className="flex flex-wrap gap-2.5">
        {colors.map((c) => (
          <label key={c.value} title={c.name} className="relative size-9">
            <input
              type="radio"
              name={name}
              aria-label={c.name}
              checked={c.value === value.toLowerCase()}
              onChange={() => onChange(c.value)}
              className="peer size-full cursor-pointer appearance-none rounded-md ring-ink ring-offset-2 ring-offset-surface checked:ring-2"
              style={{ backgroundColor: c.value }}
            />
            <i
              aria-hidden="true"
              className="fa fa-check pointer-events-none absolute inset-0 hidden place-items-center text-white peer-checked:grid"
            />
          </label>
        ))}
      </div>
    </fieldset>
  )
}
