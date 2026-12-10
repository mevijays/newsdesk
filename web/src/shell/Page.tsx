import type { ReactNode } from 'react'
import { useHeading } from '../lib/hooks'

interface Props {
  title: string
  /** Buttons beside the title. */
  actions?: ReactNode
  children: ReactNode
}

/** Title row and content area for every screen inside the shell. */
export function Page({ title, actions, children }: Props) {
  const heading = useHeading<HTMLHeadingElement>(title)
  return (
    <>
      <div className="mb-6 flex flex-wrap items-end justify-between gap-4 border-b border-line pb-4">
        <h1 ref={heading} tabIndex={-1} className="font-serif text-3xl/10 font-bold">
          {title}
        </h1>
        {actions}
      </div>
      {children}
    </>
  )
}
