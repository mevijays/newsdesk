import { releaseLabel, releasePage, useUpdates } from '../state/updates'
import { cx } from '../lib/cx'
import { Button, buttonClass, Icon } from '../ui'

const releasedOn = (iso: string) => new Date(iso).toLocaleDateString(undefined, { day: 'numeric', month: 'long', year: 'numeric' })

/** A calm line when a newer NewsDesk exists. It links to the download page; NewsDesk installs nothing itself. */
export function UpdateNotice({ className }: { className?: string }) {
  const { view, dismiss } = useUpdates()
  const status = view.kind === 'ready' ? view.status : undefined
  const url = status && releasePage(status)
  const show = status?.enabled && status.latest && !status.dismissed && url
  return (
    // The live region stays in the page, so the notice is announced when it appears.
    <div role="status" aria-label="New version of NewsDesk">
      {show && (
        <div className={cx('flex flex-wrap items-center gap-x-4 gap-y-2 border-b border-line bg-accent-wash px-4 py-3 sm:px-8', className)}>
          <p className="min-w-0 flex-1">
            <Icon name="arrow-circle-up" className="me-1 text-accent" />
            <strong>A new version of NewsDesk is ready: {releaseLabel(status)}.</strong>{' '}
            {status.publishedAt && <>Released {releasedOn(status.publishedAt)}. </>}
            You have {status.current}.
          </p>
          <div className="flex items-center gap-2">
            <a href={url} target="_blank" rel="noopener noreferrer" className={buttonClass('secondary', 'sm')}>
              Download from GitHub <Icon name="external-link" />
              <span className="sr-only"> (opens in a new tab)</span>
            </a>
            <Button size="sm" variant="ghost" onClick={() => void dismiss(status.latest!)}>
              Not now
            </Button>
          </div>
        </div>
      )}
    </div>
  )
}
