import { autoUpdate, computePosition, flip, offset, shift, type Placement } from '@floating-ui/dom'
import { useLayoutEffect, useRef, type ReactNode } from 'react'
import { cx } from '../lib/cx'

interface FloatingProps {
  /** The rectangle to stay next to, in viewport coordinates. Read again when the page scrolls or resizes. */
  anchor: () => DOMRect | null
  /** An element inside the scrolling area, so that scrolling it moves the panel too. */
  context: Element
  placement?: Placement
  className?: string
  children: ReactNode
  label?: string
  role?: string
}

/** A panel next to a place in the story, kept on screen. */
export function Floating({ anchor, context, placement = 'top', className, children, label, role }: FloatingProps) {
  const ref = useRef<HTMLDivElement>(null)
  const anchorRef = useRef(anchor)
  const updateRef = useRef<() => void>(null)
  anchorRef.current = anchor
  useLayoutEffect(() => {
    const floating = ref.current!
    const reference = {
      contextElement: context,
      getBoundingClientRect: () => anchorRef.current() ?? new DOMRect(-9999, -9999, 0, 0),
    }
    const update = () =>
      void computePosition(reference, floating, { placement, strategy: 'fixed', middleware: [offset(8), flip(), shift({ padding: 8 })] }).then(
        ({ x, y }) => Object.assign(floating.style, { left: `${x}px`, top: `${y}px` }),
      )
    updateRef.current = update
    return autoUpdate(reference, floating, update)
  }, [context, placement])
  // The anchor moves with the selection, which changes without the page scrolling.
  useLayoutEffect(() => updateRef.current?.())
  return (
    <div
      ref={ref}
      role={role}
      aria-label={label}
      className={cx('nd-floating fixed z-30 rounded-lg border border-line bg-surface text-ink shadow-float', className)}
      onMouseDown={(e) => e.target instanceof HTMLInputElement || e.target instanceof HTMLSelectElement || e.preventDefault()}
    >
      {children}
    </div>
  )
}
