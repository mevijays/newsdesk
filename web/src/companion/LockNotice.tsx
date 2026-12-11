import type { PostLock } from '../api/types'
import { Icon } from '../ui'

/**
 * A calm note that someone has the story open in WordPress's own editor. It
 * floats at the bottom of the window, away from the toasts on the other side,
 * so that it never pushes the story's toolbar.
 */
export function LockNotice({ lock }: { lock: PostLock | null }) {
  if (!lock?.known || !lock.held) return null
  const who = lock.name.trim() || 'Someone'
  return (
    <div role="status" className="fixed inset-x-4 bottom-4 z-30 flex gap-3 rounded-lg border border-line bg-accent-wash px-4 py-3 shadow-lg sm:end-auto sm:max-w-sm">
      <Icon name="pencil" className="mt-1 text-accent" />
      <p>
        <strong dir="auto">{who}</strong> is editing this on the site. Changes you both make will need comparing.
      </p>
    </div>
  )
}
