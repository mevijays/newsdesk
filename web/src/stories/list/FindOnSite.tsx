import { useEffect, useState } from 'react'
import { useNavigate } from 'react-router'
import { ApiError, errorText } from '../../api/client'
import { stories } from '../../api/stories'
import type { SitePost } from '../../api/types'
import { siteWhen } from '../../lib/siteTime'
import { useProfile } from '../../state/profile'
import { Button, Dialog, Field, Input, Spinner, useToast } from '../../ui'
import { statusWords } from '../words'

/** Searches the site itself for stories that are not on this computer, and brings one here. Needs a connection. */
export function FindOnSite({ onClose }: { onClose: () => void }) {
  const profile = useProfile()
  const navigate = useNavigate()
  const toast = useToast()
  const [search, setSearch] = useState('')
  const [page, setPage] = useState(1)
  const [result, setResult] = useState<{ items: SitePost[]; total: number; error?: string } | null>(null)
  const [busy, setBusy] = useState<number | null>(null)

  useEffect(() => {
    const ctl = new AbortController()
    const t = setTimeout(() => {
      stories.searchSite(profile.id, search, page, { signal: ctl.signal }).then(setResult, (err) => {
        if (ctl.signal.aborted) return
        const offline = err instanceof ApiError && (err.code === 'offline' || err.code === 'app_stopped')
        setResult({ items: [], total: 0, error: offline ? 'The site is not answering. Searching the site needs a connection; your own stories are still here.' : errorText(err) })
      })
    }, 300)
    return () => {
      clearTimeout(t)
      ctl.abort()
    }
  }, [profile.id, search, page])

  const open = async (p: SitePost) => {
    if (p.postId) return navigate(`/p/${profile.id}/stories/${p.postId}`)
    setBusy(p.wpId)
    try {
      const post = await stories.importFromSite(profile.id, p.wpId)
      navigate(`/p/${profile.id}/stories/${post.id}`)
    } catch (err) {
      toast({ tone: 'danger', title: 'The story was not brought here', detail: errorText(err) })
      setBusy(null)
    }
  }

  const pages = result ? Math.ceil(result.total / 20) : 0
  return (
    <Dialog title="Find a story on the site" onClose={onClose}>
      <p className="mb-4 text-soft">For older stories that are not on this computer yet. Opening one brings it here, so you can edit it offline.</p>
      <Field label="Search the site">
        <Input
          type="search"
          data-autofocus
          value={search}
          onChange={(e) => {
            setSearch(e.target.value)
            setPage(1)
          }}
        />
      </Field>
      <div aria-live="polite" className="mt-4 max-h-[50vh] overflow-y-auto">
        {!result ? (
          <Spinner label="Searching the site" />
        ) : result.error ? (
          <p className="text-warn">{result.error}</p>
        ) : !result.items.length ? (
          <p className="text-soft">Nothing on the site matches.</p>
        ) : (
          <ul className="divide-y divide-line">
            {result.items.map((p) => (
              <li key={p.wpId} className="flex items-center justify-between gap-3 py-2.5">
                <span className="min-w-0">
                  <span dir="auto" className="block font-semibold">
                    {p.title || 'Untitled story'}
                  </span>
                  <span className="text-sm text-faint">
                    {statusWords[p.status as keyof typeof statusWords] ?? p.status}, {siteWhen(p.date, profile)}
                  </span>
                </span>
                <Button size="sm" busy={busy === p.wpId} onClick={() => open(p)}>
                  {p.postId ? 'Open' : 'Bring here'}
                </Button>
              </li>
            ))}
          </ul>
        )}
      </div>
      {pages > 1 && (
        <div className="mt-3 flex items-center justify-between">
          <Button size="sm" disabled={page <= 1} onClick={() => setPage(page - 1)}>
            Previous
          </Button>
          <span className="text-sm text-soft">
            Page {page} of {pages}
          </span>
          <Button size="sm" disabled={page >= pages} onClick={() => setPage(page + 1)}>
            Next
          </Button>
        </div>
      )}
    </Dialog>
  )
}
