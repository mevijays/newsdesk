import { useEffect, useEffectEvent, useId, useRef, type ReactNode } from 'react'
import { cx } from '../lib/cx'
import { IconButton } from './Button'

interface ModalProps {
  onClose: () => void
  children: ReactNode
  className?: string
  labelledBy?: string
  label?: string
}

/**
 * A native modal dialog: the browser keeps focus inside and handles Escape.
 * Render it only while open. Mark the control to focus with data-autofocus. Focus returns to where it was.
 */
export function Modal({ onClose, children, className, label, labelledBy }: ModalProps) {
  const ref = useRef<HTMLDialogElement>(null)
  useEffect(() => {
    const dialog = ref.current!
    const before = document.activeElement
    if (!dialog.open) dialog.showModal()
    // The browser picks the first control, the close button. React's autoFocus runs too early to change that.
    dialog.querySelector<HTMLElement>('[data-autofocus]')?.focus()
    return () => {
      dialog.close()
      if (before instanceof HTMLElement && before.isConnected) before.focus()
    }
  }, [])
  // React state owns visibility, so a close the browser forces is passed up too.
  const closed = useEffectEvent(onClose)
  useEffect(() => {
    const dialog = ref.current!
    const cancel = (e: Event) => {
      if (e.target !== dialog) return
      e.preventDefault()
      closed()
    }
    dialog.addEventListener('cancel', cancel)
    return () => dialog.removeEventListener('cancel', cancel)
  }, [])
  return (
    <dialog
      ref={ref}
      aria-label={label}
      aria-labelledby={labelledBy}
      onMouseDown={(e) => e.target === e.currentTarget && onClose()}
      className={cx('bg-surface text-ink shadow-float', className)}
    >
      {children}
    </dialog>
  )
}

interface DialogProps {
  title: string
  onClose: () => void
  children: ReactNode
  /** Buttons, main action last. */
  footer?: ReactNode
}

export function Dialog({ title, onClose, children, footer }: DialogProps) {
  const id = useId()
  return (
    <Modal onClose={onClose} labelledBy={id} className="m-auto w-[min(32rem,calc(100vw-2rem))] rounded-lg">
      <div className="p-6">
        <div className="mb-3 flex items-start justify-between gap-4">
          <h2 id={id} className="font-serif text-xl/7 font-bold">
            {title}
          </h2>
          <IconButton icon="times" label="Close" onClick={onClose} className="-me-2 -mt-1.5" />
        </div>
        {children}
        {footer && <div className="mt-6 flex flex-wrap justify-end gap-3">{footer}</div>}
      </div>
    </Modal>
  )
}
