import { Fragment, useEffect, useId, useRef, useState, type ComponentProps, type KeyboardEvent, type ReactNode } from 'react'
import { cx } from '../lib/cx'
import { Icon } from './Icon'

export interface MenuItem {
  label: string
  icon?: ReactNode
  hint?: string
  onSelect: () => void
  /** Draws a line above this item. */
  divider?: boolean
}

interface MenuProps {
  items: MenuItem[]
  /** Receives the props the opening button needs. */
  trigger: (props: ComponentProps<'button'>) => ReactNode
  align?: 'start' | 'end'
  className?: string
}

export function Menu({ items, trigger, align = 'start', className }: MenuProps) {
  const [open, setOpen] = useState(false)
  const root = useRef<HTMLDivElement>(null)
  const list = useRef<HTMLDivElement>(null)
  const id = useId()

  useEffect(() => {
    if (!open) return
    list.current?.querySelector<HTMLElement>('[role=menuitem]')?.focus()
    const outside = (e: PointerEvent) => !root.current?.contains(e.target as Node) && setOpen(false)
    document.addEventListener('pointerdown', outside)
    return () => document.removeEventListener('pointerdown', outside)
  }, [open])

  const close = () => {
    setOpen(false)
    root.current?.querySelector<HTMLElement>('[aria-haspopup]')?.focus()
  }

  const onKeyDown = (e: KeyboardEvent) => {
    const all = [...(list.current?.querySelectorAll<HTMLElement>('[role=menuitem]') ?? [])]
    const now = all.indexOf(document.activeElement as HTMLElement)
    const to = { ArrowDown: now + 1, ArrowUp: now - 1, Home: 0, End: -1 }[e.key]
    if (e.key === 'Tab') setOpen(false)
    else if (e.key === 'Escape') {
      // Inside a drawer, Escape should close only this menu.
      e.preventDefault()
      e.stopPropagation()
      close()
    } else if (to !== undefined) {
      e.preventDefault()
      all.at(to % all.length)?.focus()
    }
  }

  return (
    <div ref={root} className={cx('relative', className)}>
      {trigger({
        type: 'button',
        'aria-haspopup': 'menu',
        'aria-expanded': open,
        'aria-controls': open ? id : undefined,
        onClick: () => setOpen((o) => !o),
        onKeyDown: (e) => {
          if (e.key !== 'ArrowDown' || open) return
          e.preventDefault()
          setOpen(true)
        },
      })}
      {open && (
        <div
          ref={list}
          id={id}
          role="menu"
          onKeyDown={onKeyDown}
          className={cx(
            'absolute top-full z-30 mt-1 max-h-[70vh] w-max max-w-[min(20rem,calc(100vw-2rem))] min-w-56 overflow-y-auto rounded-lg border border-line bg-surface p-1 shadow-float',
            align === 'end' ? 'end-0' : 'start-0',
          )}
        >
          {items.map((item, i) => (
            <Fragment key={i}>
              {item.divider && <div role="separator" className="my-1 border-t border-line" />}
              <button
                type="button"
                role="menuitem"
                tabIndex={-1}
                onClick={() => {
                  close()
                  item.onSelect()
                }}
                className="flex w-full items-center gap-2.5 rounded-sm px-2.5 py-2 text-start hover:bg-sunken focus-visible:bg-sunken focus-visible:-outline-offset-2"
              >
                {typeof item.icon === 'string' ? <Icon name={item.icon} className="text-soft" /> : item.icon}
                <span className="min-w-0">
                  <span dir="auto" className="block truncate">
                    {item.label}
                  </span>
                  {item.hint && <span className="block truncate text-sm text-faint">{item.hint}</span>}
                </span>
              </button>
            </Fragment>
          ))}
        </div>
      )}
    </div>
  )
}
