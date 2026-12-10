import type { ReactNode } from 'react'
import { cx } from '../lib/cx'
import { longDate } from '../lib/text'

export const Wordmark = ({ className }: { className?: string }) => (
  <span className={cx('font-serif font-black tracking-tight', className)}>NewsDesk</span>
)

/** The frame outside an open profile: nameplate, date and double rule, like a front page. */
export const FrontPage = ({ children, footer, narrow }: { children: ReactNode; footer?: ReactNode; narrow?: boolean }) => (
  <div className="mx-auto flex min-h-screen max-w-4xl flex-col px-5 sm:px-8">
    <header className="pt-8 sm:pt-12">
      <div className="mb-3 flex flex-wrap items-baseline justify-between gap-x-6">
        <Wordmark className="text-4xl/12" />
        <span className="text-sm text-soft">{longDate()}</span>
      </div>
      <div className="masthead-rule" />
    </header>
    <main className={cx('w-full flex-1 py-10 sm:py-12', narrow && 'max-w-2xl')}>{children}</main>
    {footer && (
      <footer className="flex flex-wrap items-center gap-x-5 gap-y-2 border-t border-line py-5 text-sm text-soft">
        {footer}
      </footer>
    )}
  </div>
)
