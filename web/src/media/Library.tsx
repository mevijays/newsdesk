import { useEffect, useId, useRef, useState, type DragEvent } from 'react'
import { ApiError, errorText } from '../api/client'
import { imageUrl, media, mediaFile } from '../api/media'
import type { Media, SiteMedia } from '../api/types'
import { can } from '../lib/abilities'
import { cx } from '../lib/cx'
import { useProfile } from '../state/profile'
import { useLive, useSync } from '../state/sync'
import { Button, EmptyState, Field, Icon, Input, Skeleton, Spinner, useToast } from '../ui'
import { ImageDetail } from './ImageDetail'
import { useUploads } from './uploads'

const PAGE = 60

export interface Picking {
  multiple: boolean
  onPick: (items: Media[]) => void
}

/** The images on this computer and on the site. With `picking`, it chooses images for a story. */
export function Library({ picking }: { picking?: Picking }) {
  const profile = useProfile()
  const [tab, setTab] = useState<'here' | 'site'>('here')
  const canUpload = can(profile.user, 'upload_files')
  const tabs = useId()
  if (!canUpload)
    return (
      <EmptyState icon="picture-o" title="This account cannot add images">
        WordPress does not let your account upload images on this site, so NewsDesk does not offer it. Ask your site administrator for the
        upload permission, or ask an editor to add pictures to your story.
      </EmptyState>
    )
  return (
    <div>
      <div role="tablist" aria-label="Where the images are" className="mb-4 flex gap-1 border-b border-line">
        {(
          [
            ['here', 'On this computer'],
            ['site', 'On the site'],
          ] as const
        ).map(([id, label]) => (
          <button
            key={id}
            type="button"
            role="tab"
            id={`${tabs}-${id}`}
            aria-selected={tab === id}
            aria-controls={`${tabs}-panel`}
            onClick={() => setTab(id)}
            className={cx('-mb-px min-h-10 border-b-2 px-3', tab === id ? 'border-accent font-semibold text-accent' : 'border-transparent text-soft hover:text-ink')}
          >
            {label}
          </button>
        ))}
      </div>
      <div role="tabpanel" id={`${tabs}-panel`} aria-labelledby={`${tabs}-${tab}`}>
        {tab === 'here' ? <HereTab picking={picking} /> : <SiteTab picking={picking} />}
      </div>
    </div>
  )
}

function HereTab({ picking }: { picking?: Picking }) {
  const profile = useProfile()
  const { poke } = useSync()
  const [search, setSearch] = useState('')
  const [limit, setLimit] = useState(PAGE)
  const [open, setOpen] = useState<Media | null>(null)
  const [chosen, setChosen] = useState<Media[]>([])
  const [dragging, setDragging] = useState(false)
  const input = useRef<HTMLInputElement>(null)
  const list = useLive((signal) => media.list(profile.id, { search: search.trim(), limit }, { signal }), [profile.id, search, limit])
  const uploads = useUploads(profile.id, (m) => {
    list.reload()
    poke()
    if (picking) setChosen((c) => (picking.multiple ? [...c, m] : [m]))
  })

  const drop = (e: DragEvent) => {
    e.preventDefault()
    setDragging(false)
    uploads.add(e.dataTransfer.files)
  }

  const choose = (m: Media) => {
    if (!picking) return setOpen(m)
    if (!picking.multiple) return picking.onPick([m])
    setChosen((c) => (c.some((x) => x.id === m.id) ? c.filter((x) => x.id !== m.id) : [...c, m]))
  }

  const items = list.data?.items
  return (
    <div
      onDragOver={(e) => {
        if (![...e.dataTransfer.types].includes('Files')) return
        e.preventDefault()
        setDragging(true)
      }}
      onDragLeave={(e) => !e.currentTarget.contains(e.relatedTarget as Node) && setDragging(false)}
      onDrop={drop}
      className={cx('relative rounded-lg', dragging && 'outline-2 outline-offset-4 outline-accent outline-dashed')}
    >
      <div className="mb-4 flex flex-wrap items-end gap-3">
        <Field label={<span className="sr-only">Search images</span>} className="min-w-48 flex-1">
          <Input type="search" placeholder="Search by name, description or credit" value={search} onChange={(e) => setSearch(e.target.value)} />
        </Field>
        <input ref={input} type="file" accept="image/jpeg,image/png,image/gif,image/webp" multiple hidden onChange={(e) => (uploads.add(e.target.files ?? []), (e.target.value = ''))} />
        <Button icon="upload" onClick={() => input.current?.click()}>
          Add images
        </Button>
      </div>
      <p className="mb-3 text-sm text-faint">You can also drop pictures here. They stay on this computer until a story that uses them is sent.</p>

      {uploads.list.length > 0 && (
        <div className="mb-4 rounded-md border border-line p-3" aria-live="polite">
          <div className="mb-1 flex items-center justify-between">
            <p className="font-semibold">
              {uploads.list.filter((u) => u.state === 'done').length} of {uploads.list.length} added
            </p>
            <Button size="sm" variant="ghost" onClick={uploads.clear}>
              Clear
            </Button>
          </div>
          <ul className="space-y-1 text-sm">
            {uploads.list.map((u) => (
              <li key={u.key} className="flex items-start gap-2">
                {u.state === 'failed' ? (
                  <Icon name="exclamation-circle" className="mt-0.5 text-danger" />
                ) : u.state === 'done' ? (
                  <Icon name="check" className="mt-0.5 text-ok" />
                ) : (
                  <Spinner className="text-faint" />
                )}
                <span className="min-w-0 wrap-anywhere">
                  {u.name}
                  {u.state === 'waiting' && <span className="text-faint"> waiting</span>}
                  {u.error && <span className="block text-danger">{u.error}</span>}
                </span>
              </li>
            ))}
          </ul>
        </div>
      )}

      {!items ? (
        <div className="grid grid-cols-2 gap-3 sm:grid-cols-4 lg:grid-cols-5">
          {[1, 2, 3, 4, 5].map((i) => (
            <Skeleton key={i} className="aspect-square" />
          ))}
        </div>
      ) : !items.length ? (
        <EmptyState icon="picture-o" title={search ? 'No image matches' : 'No images yet'}>
          {search ? 'Try other words, or look on the site.' : 'Add pictures from this computer, or bring them from the site’s library.'}
        </EmptyState>
      ) : (
        <ul className="grid grid-cols-2 gap-3 sm:grid-cols-4 lg:grid-cols-5">
          {items.map((m) => {
            const selected = chosen.some((c) => c.id === m.id)
            return (
              <li key={m.id}>
                <button
                  type="button"
                  onClick={() => choose(m)}
                  aria-pressed={picking?.multiple ? selected : undefined}
                  className={cx('group block w-full overflow-hidden rounded-md border-2 bg-surface text-start', selected ? 'border-accent' : 'border-transparent')}
                >
                  <span className="relative block aspect-square bg-sunken">
                    <Thumb key={m.id} src={mediaFile(m.id, 'thumb')} className="size-full object-cover" />
                    {selected && <Icon name="check-circle" className="absolute end-1.5 top-1.5 rounded-full bg-surface text-xl text-accent" />}
                    {!m.altText && (
                      <span className="absolute start-1.5 bottom-1.5 rounded-sm bg-warn-wash px-1.5 text-xs font-semibold text-warn">No description</span>
                    )}
                  </span>
                  <span dir="auto" className="block truncate px-1 py-1 text-sm">
                    {m.altText || m.fileName}
                  </span>
                </button>
                {picking && (
                  <button type="button" onClick={() => setOpen(m)} className="px-1 text-sm text-accent underline underline-offset-3">
                    Details<span className="sr-only"> of {m.fileName}</span>
                  </button>
                )}
              </li>
            )
          })}
        </ul>
      )}
      {list.data && list.data.total > items!.length && (
        <div className="mt-4 text-center">
          <Button onClick={() => setLimit(limit + PAGE)}>Show more images</Button>
        </div>
      )}
      {picking?.multiple && (
        <div className="sticky bottom-0 mt-4 flex items-center justify-end gap-3 border-t border-line bg-surface py-3">
          <span className="text-sm text-soft">{chosen.length} chosen</span>
          <Button variant="primary" disabled={!chosen.length} onClick={() => picking.onPick(chosen)}>
            Insert {chosen.length > 1 ? `${chosen.length} images` : 'image'}
          </Button>
        </div>
      )}
      {open && (
        <ImageDetail
          image={open}
          canEdit
          onClose={() => setOpen(null)}
          onChanged={(m) => {
            list.reload()
            if (m && m.id !== open.id) setOpen(m)
            setChosen((c) => c.map((x) => (m && x.id === m.id ? m : x)).filter((x) => m || x.id !== open.id))
          }}
        />
      )}
    </div>
  )
}

function SiteTab({ picking }: { picking?: Picking }) {
  const profile = useProfile()
  const toast = useToast()
  const [search, setSearch] = useState('')
  const [page, setPage] = useState(1)
  const [busy, setBusy] = useState<number | null>(null)
  const [result, setResult] = useState<{ items: SiteMedia[]; total: number } | { error: string } | null>(null)

  useEffect(() => {
    const ctl = new AbortController()
    const t = setTimeout(() => {
      media.searchSite(profile.id, search.trim(), page, { signal: ctl.signal }).then(
        (r) => setResult((old) => (page > 1 && old && 'items' in old ? { items: [...old.items, ...r.items], total: r.total } : r)),
        (err) =>
          !ctl.signal.aborted &&
          setResult({
            error:
              err instanceof ApiError && (err.code === 'offline' || err.code === 'app_stopped')
                ? 'The site is not answering. Its library needs a connection; images on this computer still work.'
                : errorText(err),
          }),
      )
    }, 300)
    return () => {
      clearTimeout(t)
      ctl.abort()
    }
  }, [profile.id, search, page])

  const use = async (s: SiteMedia) => {
    setBusy(s.wpId)
    try {
      const m = await media.importFromSite(profile.id, s.wpId)
      if (picking) picking.onPick([m])
      else toast({ title: 'Kept on this computer', detail: 'You can now use it offline.' })
    } catch (err) {
      toast({ tone: 'danger', title: 'The image was not brought here', detail: errorText(err) })
    }
    setBusy(null)
  }

  return (
    <div>
      <Field label={<span className="sr-only">Search the site’s images</span>} className="mb-4">
        <Input
          type="search"
          placeholder="Search the site’s library"
          value={search}
          onChange={(e) => {
            setSearch(e.target.value)
            setPage(1)
          }}
        />
      </Field>
      {!result ? (
        <Spinner label="Asking the site" />
      ) : 'error' in result ? (
        <p className="text-warn">{result.error}</p>
      ) : !result.items.length ? (
        <p className="text-soft">Nothing in the site’s library matches.</p>
      ) : (
        <>
          <ul className="grid grid-cols-2 gap-3 sm:grid-cols-4 lg:grid-cols-5">
            {result.items.map((s) => (
              <li key={s.wpId} className="overflow-hidden rounded-md border border-line bg-surface">
                <Thumb key={s.wpId} src={imageUrl(profile, s.thumbUrl)} className="aspect-square w-full bg-sunken object-cover" />
                <div className="p-1.5">
                  <p dir="auto" className="truncate text-sm">
                    {s.altText || s.fileName}
                  </p>
                  <Button size="sm" className="mt-1 w-full" busy={busy === s.wpId} onClick={() => use(s)}>
                    {picking ? 'Use' : s.mediaId ? 'On this computer' : 'Keep here'}
                  </Button>
                </div>
              </li>
            ))}
          </ul>
          {result.total > result.items.length && (
            <div className="mt-4 text-center">
              <Button onClick={() => setPage(page + 1)}>Show more</Button>
            </div>
          )}
        </>
      )}
    </div>
  )
}

/** A picture that may not be available, such as a site image while the site is offline. */
function Thumb({ src, className }: { src: string; className: string }) {
  const [failed, setFailed] = useState(false)
  if (failed)
    return (
      <span className={cx(className, 'flex flex-col items-center justify-center gap-1 bg-sunken text-center text-xs text-soft')}>
        <Icon name="picture-o" className="text-2xl text-faint" />
        Not available now
      </span>
    )
  return <img src={src} alt="" loading="lazy" className={className} onError={() => setFailed(true)} />
}
