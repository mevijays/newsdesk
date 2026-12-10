import type { ReactNode } from 'react'
import { useHeading } from '../lib/hooks'
import { Icon, Skeleton } from '../ui'
import { FrontPage } from './FrontPage'

interface Props {
  icon: string
  title: string
  children: ReactNode
  action?: ReactNode
}

/** Replaces the whole app when nothing else can be done in this tab. */
export function FullScreen({ icon, title, children, action }: Props) {
  const heading = useHeading<HTMLHeadingElement>(title)
  return (
    <FrontPage narrow>
      <Icon name={icon} className="mb-5 text-3xl text-accent" />
      <h1 ref={heading} tabIndex={-1} className="font-serif text-3xl/10 font-bold">
        {title}
      </h1>
      <div className="mt-3 space-y-3 text-lg/7 text-soft">{children}</div>
      {action && <div className="mt-6">{action}</div>}
    </FrontPage>
  )
}

export const Loading = () => (
  <FrontPage>
    <p role="status" className="sr-only">
      Opening NewsDesk
    </p>
    <Skeleton className="mb-8 h-10 w-56" />
    <div className="grid gap-5 sm:grid-cols-2">
      <Skeleton className="h-56" />
      <Skeleton className="h-56" />
    </div>
  </FrontPage>
)
