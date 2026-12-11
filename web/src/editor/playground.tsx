// A page for trying the editor by hand: open /src/editor/playground.html on the Vite dev server.
// It is not an entry of the production build.

import '../index.css'
import { StrictMode, useMemo, useRef, useState } from 'react'
import { createRoot } from 'react-dom/client'
import type { Media } from '../api/types'
import { applyTheme } from '../lib/theme'
import { ToastProvider, useToast } from '../ui'
import { isBlock, scanBlocks } from './blocks'
import type { EditorHandle, EditorHost } from './contract'
import { renderStory, StoryEditor, storyStats } from './index'
import { MEDIA_URL } from './media'
import { fixtures } from './testing'

const EMPTY = ''
const stories: Record<string, string> = { 'New story': EMPTY, ...fixtures }

let mediaCount = 0
const swatch = (hue: number, label: string) =>
  'data:image/svg+xml;charset=utf-8,' +
  encodeURIComponent(
    `<svg xmlns="http://www.w3.org/2000/svg" width="800" height="450"><rect width="800" height="450" fill="hsl(${hue} 45% 55%)"/><text x="400" y="235" font-size="40" text-anchor="middle" fill="white" font-family="sans-serif">${label}</text></svg>`,
  )

function fakeMedia(name: string): Media {
  const id = `pg${++mediaCount}`
  return {
    id,
    profileId: 'playground',
    wpId: 0,
    sha256: '',
    fileName: name,
    mime: 'image/svg+xml',
    width: 800,
    height: 450,
    size: 1000,
    altText: `Picture ${mediaCount}`,
    caption: `Caption of picture ${mediaCount}.`,
    credit: 'Photo: Playground',
    remoteUrl: '',
    uploadState: 'local',
    createdAt: new Date().toISOString(),
  }
}

/** Changed blocks, by comparing the block sources at the top level. */
function changes(before: string, after: string) {
  const a = scanBlocks(before).filter(isBlock).map((b) => b.source)
  const b = scanBlocks(after).filter(isBlock).map((p) => p.source)
  const kept = b.filter((s) => a.includes(s)).length
  return { kept, changed: b.length - kept, removed: a.filter((s) => !b.includes(s)).length }
}

function Playground() {
  const [name, setName] = useState('wp72-143-hindi-143.html')
  const [content, setContent] = useState(stories[name]!)
  const [markup, setMarkup] = useState(content)
  const [view, setView] = useState<'markup' | 'preview'>('markup')
  const [canUseImages, setCanUseImages] = useState(true)
  const [readOnly, setReadOnly] = useState(false)
  const [loadKey, setLoadKey] = useState(0)
  const editor = useRef<EditorHandle>(null)
  const toast = useToast()

  const host: EditorHost = useMemo(
    () => ({
      canUseImages,
      pickImages: async ({ multiple }) => (multiple ? [1, 2, 3] : [1]).map(() => fakeMedia('library.svg')),
      uploadImage: (file) =>
        new Promise((resolve, reject) =>
          setTimeout(() => (/fail/i.test(file.name) ? reject(new Error('The pretend service refused it.')) : resolve(fakeMedia(file.name))), 1500),
        ),
      imageUrl: (src) => (src.startsWith(MEDIA_URL) ? swatch(Number(src.replace(/\D/g, '')) * 47, src.slice(MEDIA_URL.length)) : src),
      notify: (message, tone) => toast({ title: message, tone: tone === 'danger' ? 'danger' : 'warn' }),
    }),
    [canUseImages, toast],
  )

  const load = (next: string) => {
    setName(next)
    setContent(stories[next]!)
    setMarkup(stories[next]!)
    setLoadKey((k) => k + 1)
  }
  const stats = storyStats(markup)
  const diff = changes(content, markup)

  return (
    <div className="grid min-h-screen gap-4 bg-paper p-3 text-ink lg:grid-cols-[minmax(0,1fr)_minmax(0,32rem)] lg:p-6">
      <main className="min-w-0">
        <div className="mb-3 flex flex-wrap items-center gap-3 text-sm">
          <h1 className="font-serif text-xl font-bold">Editor playground</h1>
          <select aria-label="Story" value={name} onChange={(e) => load(e.target.value)} className="min-h-9 rounded-md border border-edge bg-surface px-2">
            {Object.keys(stories).map((s) => (
              <option key={s}>{s}</option>
            ))}
          </select>
          <label className="inline-flex items-center gap-1.5">
            <input type="checkbox" checked={canUseImages} onChange={(e) => setCanUseImages(e.target.checked)} /> Can add pictures
          </label>
          <label className="inline-flex items-center gap-1.5">
            <input type="checkbox" checked={readOnly} onChange={(e) => setReadOnly(e.target.checked)} /> Read only
          </label>
          <select aria-label="Theme" onChange={(e) => applyTheme(e.target.value as 'system')} className="min-h-9 rounded-md border border-edge bg-surface px-2">
            <option value="system">System theme</option>
            <option value="light">Light</option>
            <option value="dark">Dark</option>
          </select>
        </div>
        <StoryEditor
          ref={editor}
          content={content}
          loadKey={`${name}:${loadKey}:${readOnly}`}
          onChange={() => setMarkup(editor.current!.getContent())}
          host={host}
          readOnly={readOnly}
          lang={/\p{Script=Devanagari}/u.test(content) ? 'hi' : 'en'}
        />
      </main>
      <aside className="min-w-0 text-sm">
        <p className="mb-2" role="status">
          {markup === content ? <strong className="text-ok">Unchanged: byte for byte the loaded story.</strong> : <strong>Changed.</strong>}{' '}
          {diff.kept} blocks kept exactly, {diff.changed} new or changed, {diff.removed} removed. {stats.words} words, {stats.characters} characters,{' '}
          {stats.readingMinutes} min.
        </p>
        <div className="mb-2 flex gap-2">
          <button className="rounded-md border border-edge px-2 py-1" onClick={() => setView('markup')} aria-pressed={view === 'markup'}>
            Block markup
          </button>
          <button className="rounded-md border border-edge px-2 py-1" onClick={() => setView('preview')} aria-pressed={view === 'preview'}>
            renderStory
          </button>
          <button className="rounded-md border border-edge px-2 py-1" onClick={() => void navigator.clipboard.writeText(markup)}>
            Copy markup
          </button>
        </div>
        {view === 'markup' ? (
          <pre data-testid="markup" className="max-h-[80vh] overflow-auto rounded-md border border-line bg-surface p-3 font-mono text-xs whitespace-pre-wrap">
            {markup}
          </pre>
        ) : (
          <div
            className="nd-story-preview max-h-[80vh] overflow-auto rounded-md border border-line bg-surface p-4"
            dangerouslySetInnerHTML={{ __html: renderStory(markup, host.imageUrl) }}
          />
        )}
      </aside>
    </div>
  )
}

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <ToastProvider>
      <Playground />
    </ToastProvider>
  </StrictMode>,
)
