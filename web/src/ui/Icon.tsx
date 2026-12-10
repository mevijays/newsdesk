import { cx } from '../lib/cx'

/** A Font Awesome 4.7 icon, by name without the "fa-" prefix. Always decorative: put meaning in text. */
export const Icon = ({ name, className }: { name: string; className?: string }) => (
  <i className={cx('fa fa-fw shrink-0', `fa-${name}`, className)} aria-hidden="true" />
)

/** Pair it with visible text, or pass a label. */
export const Spinner = ({ label, className }: { label?: string; className?: string }) => (
  <span role={label ? 'status' : undefined} className={className}>
    <Icon name="circle-o-notch" className="animate-spin" />
    {label && <span className="sr-only">{label}</span>}
  </span>
)

export const Skeleton = ({ className }: { className?: string }) => (
  <div aria-hidden="true" className={cx('animate-shimmer rounded-md bg-sunken', className)} />
)
