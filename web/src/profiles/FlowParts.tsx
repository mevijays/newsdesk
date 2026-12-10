import type { ReactNode } from 'react'
import { cx } from '../lib/cx'
import { useHeading } from '../lib/hooks'

const names = ['Site address', 'Approval', 'Finish']

export const Steps = ({ current }: { current: number }) => (
  <ol aria-label="Progress" className="mb-8 grid grid-cols-3 gap-2 text-sm">
    {names.map((name, i) => (
      <li
        key={name}
        aria-current={i === current ? 'step' : undefined}
        className={cx(
          'border-t-3 pt-2',
          i <= current ? 'border-accent' : 'border-line',
          i === current ? 'font-semibold text-ink' : 'text-faint',
        )}
      >
        {name}
        {i < current && <span className="sr-only"> (done)</span>}
      </li>
    ))}
  </ol>
)

/** One screen of the flow. Its heading takes focus so the change is announced. */
export function StepBody({ title, children, actions }: { title: string; children: ReactNode; actions?: ReactNode }) {
  const heading = useHeading<HTMLHeadingElement>(title)
  return (
    <>
      <h1 ref={heading} tabIndex={-1} className="font-serif text-3xl/10 font-bold text-balance wrap-anywhere">
        {title}
      </h1>
      <div className="mt-4 space-y-5">{children}</div>
      {actions && <div className="mt-7 flex flex-wrap gap-3">{actions}</div>}
    </>
  )
}
