import { useId, useState, type KeyboardEvent, type ReactNode } from 'react'
import { mediaFile } from '../../api/media'
import type { Media, Term } from '../../api/types'
import { cleanSlug, suggestSlug } from '../../lib/slug'
import { Button, Field, Icon, Input } from '../../ui'
import { categoryTree } from '../terms'

export function Categories({ all, value, onChange, readOnly }: { all: Term[]; value: number[]; onChange: (ids: number[]) => void; readOnly: boolean }) {
  const [filter, setFilter] = useState('')
  const id = useId()
  const tree = categoryTree(all)
  const words = filter.trim().toLowerCase()
  const shown = words ? tree.filter(({ term }) => term.name.toLowerCase().includes(words)) : tree
  return (
    <fieldset>
      <legend className="sr-only">Categories</legend>
      {tree.length > 8 && (
        <Field label={<span className="sr-only">Find a category</span>} className="mb-2">
          <Input type="search" placeholder="Find a category" value={filter} onChange={(e) => setFilter(e.target.value)} />
        </Field>
      )}
      {!tree.length && <p className="text-sm text-faint">The site’s categories arrive with the first sync.</p>}
      <ul id={id} className="max-h-60 space-y-0.5 overflow-y-auto">
        {shown.map(({ term, depth }) => (
          <li key={term.wpId} style={{ paddingInlineStart: words ? 0 : `${depth * 1.25}rem` }}>
            <label className="flex min-h-8 items-center gap-2 rounded-sm px-1 hover:bg-sunken">
              <input
                type="checkbox"
                disabled={readOnly}
                checked={value.includes(term.wpId)}
                onChange={(e) => onChange(e.target.checked ? [...value, term.wpId] : value.filter((x) => x !== term.wpId))}
                className="size-4 accent-accent"
              />
              <span dir="auto">{term.name}</span>
            </label>
          </li>
        ))}
      </ul>
    </fieldset>
  )
}

/** Tag names. New names are fine: the site creates them when the story is sent. */
export function Tags({ all, value, onChange, readOnly }: { all: Term[]; value: string[]; onChange: (tags: string[]) => void; readOnly: boolean }) {
  const [typed, setTyped] = useState('')
  const [active, setActive] = useState(0)
  const listId = useId()
  const has = (name: string) => value.some((v) => v.toLowerCase() === name.toLowerCase())
  const words = typed.trim().toLowerCase()
  const suggestions = words
    ? all.filter((t) => t.name.toLowerCase().includes(words) && !has(t.name)).sort((a, b) => b.count - a.count).slice(0, 6)
    : []
  const add = (name: string) => {
    const clean = name.trim().replace(/,+$/, '')
    if (clean && !has(clean)) onChange([...value, clean])
    setTyped('')
    setActive(0)
  }
  const keys = (e: KeyboardEvent<HTMLInputElement>) => {
    if (e.key === 'Enter' || e.key === ',') {
      e.preventDefault()
      add(suggestions[active]?.name ?? typed)
    } else if (e.key === 'ArrowDown' && suggestions.length) {
      e.preventDefault()
      setActive((active + 1) % suggestions.length)
    } else if (e.key === 'ArrowUp' && suggestions.length) {
      e.preventDefault()
      setActive((active - 1 + suggestions.length) % suggestions.length)
    } else if (e.key === 'Backspace' && !typed && value.length) onChange(value.slice(0, -1))
  }
  const fresh = typed.trim() && !all.some((t) => t.name.toLowerCase() === words) && !has(typed.trim())
  return (
    <div>
      {value.length > 0 && (
        <ul className="mb-2 flex flex-wrap gap-1.5">
          {value.map((t) => (
            <li key={t} className="flex items-center gap-1 rounded-sm bg-sunken ps-2 text-sm">
              <span dir="auto">{t}</span>
              {!readOnly && (
                <button type="button" aria-label={`Remove tag ${t}`} onClick={() => onChange(value.filter((x) => x !== t))} className="grid size-7 place-items-center rounded-sm text-soft hover:text-ink">
                  <Icon name="times" />
                </button>
              )}
            </li>
          ))}
        </ul>
      )}
      {!readOnly && (
        <div className="relative">
          <Field label={<span className="sr-only">Add a tag</span>} hint={fresh ? `“${typed.trim()}” is new. It will be created on the site.` : 'Press Enter or a comma to add.'}>
            <Input
              value={typed}
              placeholder="Add a tag"
              role="combobox"
              aria-expanded={suggestions.length > 0}
              aria-controls={listId}
              aria-autocomplete="list"
              aria-activedescendant={suggestions.length ? `${listId}-${active}` : undefined}
              onChange={(e) => {
                setTyped(e.target.value)
                setActive(0)
              }}
              onKeyDown={keys}
              onBlur={() => typed.trim() && add(typed)}
            />
          </Field>
          {suggestions.length > 0 && (
            <ul id={listId} role="listbox" aria-label="Tags on the site" className="absolute inset-x-0 top-11 z-20 rounded-md border border-line bg-surface p-1 shadow-float">
              {suggestions.map((t, i) => (
                <li
                  key={t.wpId}
                  id={`${listId}-${i}`}
                  role="option"
                  aria-selected={i === active}
                  onMouseDown={(e) => {
                    e.preventDefault()
                    add(t.name)
                  }}
                  className={`flex cursor-pointer justify-between rounded-sm px-2 py-1.5 ${i === active ? 'bg-sunken' : ''}`}
                >
                  <span dir="auto">{t.name}</span>
                  <span className="text-sm text-faint">{t.count}</span>
                </li>
              ))}
            </ul>
          )}
        </div>
      )}
    </div>
  )
}

interface FeaturedProps {
  image: Media | null
  missing: boolean
  canUpload: boolean
  readOnly: boolean
  onPick: () => void
  onRemove: () => void
}

export function FeaturedImage({ image, missing, canUpload, readOnly, onPick, onRemove }: FeaturedProps) {
  if (!canUpload && !image)
    return <p className="text-sm text-faint">Your account cannot add images on this site. An editor can add one later.</p>
  return (
    <div>
      {image ? (
        <>
          <img src={mediaFile(image.id, 'thumb')} alt={image.altText} className="aspect-video w-full rounded-md bg-sunken object-cover" />
          {!image.altText && (
            <p className="mt-1.5 text-sm text-warn">
              <Icon name="exclamation-triangle" /> No description. Add one in the image library.
            </p>
          )}
        </>
      ) : missing ? (
        <p className="text-sm text-warn">The chosen image is no longer on this computer.</p>
      ) : (
        <p className="text-sm text-faint">No featured image. Most sites show it on the front page and when the story is shared.</p>
      )}
      {!readOnly && canUpload && (
        <div className="mt-2 flex flex-wrap gap-2">
          <Button size="sm" icon="picture-o" onClick={onPick}>
            {image ? 'Change' : 'Choose image'}
          </Button>
          {(image || missing) && (
            <Button size="sm" variant="ghost" onClick={onRemove}>
              Remove
            </Button>
          )}
        </div>
      )}
    </div>
  )
}

/** The web address. Hindi and Hinglish headlines get a Latin-letter suggestion, which the writer may change. */
export function SlugField({ slug, title, link, readOnly, onChange }: { slug: string; title: string; link: string; readOnly: boolean; onChange: (s: string) => void }) {
  const suggestion = suggestSlug(title)
  const offer = suggestion && suggestion !== slug && (!slug || /[^\x00-\x7f]/.test(slug))
  return (
    <div>
      <Field label="Web address" hint={link ? <span className="wrap-anywhere">Now: {link}</span> : 'The last part of the story’s address on the site.'}>
        <Input
          value={slug}
          readOnly={readOnly}
          placeholder={suggestion || 'Made from the headline'}
          spellCheck={false}
          onChange={(e) => onChange(e.target.value)}
          onBlur={(e) => onChange(cleanSlug(e.target.value))}
        />
      </Field>
      {offer && !readOnly && (
        <div className="mt-1.5 flex flex-wrap items-center gap-2 text-sm">
          <span className="text-soft">Suggested:</span>
          <code className="wrap-anywhere">{suggestion}</code>
          <Button size="sm" variant="ghost" onClick={() => onChange(suggestion)}>
            Use it
          </Button>
        </div>
      )}
    </div>
  )
}

/** fix names the section for the checklist's Fix buttons (data-fix). */
export function PanelSection({ title, children, defaultOpen = true, fix }: { title: string; children: ReactNode; defaultOpen?: boolean; fix?: string }) {
  return (
    <details open={defaultOpen} data-fix={fix} className="group border-b border-line py-3">
      <summary className="flex min-h-8 cursor-pointer list-none items-center justify-between font-semibold">
        {title}
        <Icon name="angle-down" className="text-faint transition-transform group-open:rotate-180" />
      </summary>
      <div className="pt-2">{children}</div>
    </details>
  )
}

