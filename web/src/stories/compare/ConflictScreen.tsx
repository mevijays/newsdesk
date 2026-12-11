import { useMemo, useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router'
import { errorText } from '../../api/client'
import { imageUrl } from '../../api/media'
import { stories, type Resolution } from '../../api/stories'
import type { Conflict } from '../../api/types'
import { siteWhen } from '../../lib/siteTime'
import { whenUsed } from '../../lib/text'
import { Page } from '../../shell/Page'
import { useProfile } from '../../state/profile'
import { useLive, useSync } from '../../state/sync'
import { Button, EmptyState, Icon, RadioGroup, Skeleton, useToast } from '../../ui'
import { plainText, renderStory } from '../editor'
import { openSaver } from '../registry'
import { categoryTree, useTerms } from '../terms'
import { SideBySide } from './SideBySide'

const choices: { value: Resolution; title: string; text: string }[] = [
  { value: 'mine', title: 'Keep mine', text: 'Your version goes to the site and replaces the one there.' },
  { value: 'theirs', title: 'Take the site’s version', text: 'The site’s version replaces yours here. Yours is kept in this story’s history, so you can get it back.' },
  { value: 'copy', title: 'Keep both', text: 'The site’s version replaces yours here, and yours becomes a separate new draft.' },
]

/** Mine and theirs side by side, in words a reader can follow, and three ways to settle it. */
export default function ConflictScreen() {
  const { storyId = '' } = useParams()
  const profile = useProfile()
  const navigate = useNavigate()
  const toast = useToast()
  const { poke } = useSync()
  const conflict = useLive((signal) => stories.conflict(storyId, { signal }), [storyId])
  const categories = categoryTree(useTerms('category'))
  const [asPage, setAsPage] = useState(false)
  const [busy, setBusy] = useState<Resolution | null>(null)
  const back = `/p/${profile.id}/stories/${storyId}`

  const settle = async (choice: Resolution) => {
    setBusy(choice)
    try {
      const saver = openSaver(storyId)
      const resolve = () => stories.resolve(storyId, choice)
      let copyId: string | undefined
      if (saver)
        await saver.act(async () => {
          const r = await resolve()
          copyId = r.copyId
          return r.post
        }, true)
      else copyId = (await resolve()).copyId
      poke()
      toast({
        title: choice === 'mine' ? 'Your version will be sent' : choice === 'theirs' ? 'The site’s version is in place' : 'Both are kept',
        detail: choice === 'copy' ? 'Yours is now a separate draft.' : undefined,
      })
      navigate(choice === 'copy' && copyId ? `/p/${profile.id}/stories/${copyId}` : back)
    } catch (err) {
      toast({ tone: 'danger', title: 'It was not settled', detail: errorText(err) })
      setBusy(null)
    }
  }

  if (conflict.error)
    return (
      <Page title="Compare versions">
        <EmptyState icon="check" title="Nothing to compare" action={<Link to={back}>Back to the story</Link>}>
          This story is no longer changed on both sides.
        </EmptyState>
      </Page>
    )
  const c = conflict.data
  return (
    <Page title="Changed on both sides" actions={<Link to={back} className="text-accent underline underline-offset-3">Back to the story</Link>}>
      {!c ? (
        <Skeleton className="h-96" />
      ) : (
        <>
          <p className="mb-5 max-w-prose text-soft">
            You changed this story on this computer ({whenUsed(c.mine.updatedAt)}), and someone changed it on the site ({siteWhen(c.theirs.modified, profile)}). Nothing has
            been sent or thrown away yet. Look at both, then choose.
          </p>
          <Fields conflict={c} names={(ids) => ids.map((id) => categories.find((t) => t.term.wpId === id)?.term.name ?? `#${id}`).sort((a, b) => a.localeCompare(b)).join(', ') || 'None'} />
          <div className="my-4 flex items-center gap-3">
            <RadioGroup
              inline
              legend="Show"
              options={[
                { value: 'words', label: 'The words' },
                { value: 'page', label: 'As on the page' },
              ]}
              value={asPage ? 'page' : 'words'}
              onChange={(v) => setAsPage(v === 'page')}
            />
          </div>
          {asPage ? (
            <Rendered conflict={c} />
          ) : (
            <SideBySide left={{ label: 'Yours, on this computer', text: plainText(c.mine.content ?? '') }} right={{ label: 'On the site', text: plainText(c.theirs.content) }} />
          )}
          <h2 className="mt-8 mb-3 font-serif text-xl font-bold">What should happen?</h2>
          <ul className="grid gap-3 md:grid-cols-3">
            {choices.map((ch) => (
              <li key={ch.value} className="flex flex-col rounded-lg border border-line bg-surface p-4">
                <h3 className="font-semibold">{ch.title}</h3>
                <p className="mt-1 mb-4 flex-1 text-soft">{ch.text}</p>
                <Button variant={ch.value === 'mine' ? 'primary' : 'secondary'} busy={busy === ch.value} disabled={!!busy && busy !== ch.value} onClick={() => settle(ch.value)}>
                  {ch.title}
                </Button>
              </li>
            ))}
          </ul>
        </>
      )}
    </Page>
  )
}

function Fields({ conflict: c, names }: { conflict: Conflict; names: (ids: number[]) => string }) {
  const rows = [
    ['Headline', c.mine.title, c.theirs.title],
    ['Summary', c.mine.excerpt, c.theirs.excerpt],
    ['Web address', c.mine.slug, c.theirs.slug],
    ['Categories', names(c.mine.categories ?? []), names(c.theirs.categories ?? [])],
  ].filter(([, a, b]) => a !== b)
  if (!rows.length) return null
  return (
    <table className="w-full border-collapse text-start">
      <thead>
        <tr className="border-b border-line text-sm text-soft">
          <th className="py-2 pe-3 text-start font-semibold">Differs</th>
          <th className="py-2 pe-3 text-start font-semibold">Yours</th>
          <th className="py-2 text-start font-semibold">On the site</th>
        </tr>
      </thead>
      <tbody>
        {rows.map(([label, a, b]) => (
          <tr key={label} className="border-b border-line align-top">
            <th scope="row" className="py-2 pe-3 text-start font-semibold">
              {label}
            </th>
            <td dir="auto" className="py-2 pe-3 wrap-anywhere">
              {a || <span className="text-faint">Empty</span>}
            </td>
            <td dir="auto" className="py-2 wrap-anywhere">
              {b || <span className="text-faint">Empty</span>}
            </td>
          </tr>
        ))}
      </tbody>
    </table>
  )
}

function Rendered({ conflict: c }: { conflict: Conflict }) {
  const profile = useProfile()
  // renderStory output is cleaned, so it can sit in the page with the editor's reading styles.
  const html = useMemo(() => {
    const url = (src: string) => imageUrl(profile, src)
    return [renderStory(c.mine.content ?? '', url), renderStory(c.theirs.content, url)]
  }, [c, profile])
  return (
    <div className="grid gap-4 md:grid-cols-2">
      {(['Yours, on this computer', 'On the site'] as const).map((label, i) => (
        <section key={label} aria-label={label} className="min-w-0 rounded-lg border border-line bg-surface p-4">
          <h3 className="mb-2 text-sm font-semibold text-soft">
            <Icon name={i ? 'globe' : 'laptop'} /> {label}
          </h3>
          <div dir="auto" className="nd-story-preview" dangerouslySetInnerHTML={{ __html: html[i]! }} />
        </section>
      ))}
    </div>
  )
}
