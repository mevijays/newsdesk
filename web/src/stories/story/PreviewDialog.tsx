import { useMemo, useState } from 'react'
import { imageUrl, mediaFile } from '../../api/media'
import type { Media, Profile } from '../../api/types'
import { isWebUrl } from '../../lib/text'
import { Icon, IconButton, Modal, RadioGroup } from '../../ui'
import type { FullPost } from '../fields'
import { renderStory } from '../editor'
import { headline } from '../words'

const widths = { desktop: 1100, tablet: 768, phone: 375 } as const
type Width = keyof typeof widths

const escape = (s: string) => s.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/"/g, '&quot;')

/** The editor's reading styles and the app's fonts, copied so the preview reads like the editor. */
function readingStyles(): string {
  const found: string[] = []
  const walk = (rules: CSSRuleList) => {
    for (const rule of Array.from(rules)) {
      if (rule instanceof CSSFontFaceRule) found.push(rule.cssText)
      else if (rule instanceof CSSStyleRule) {
        if (rule.selectorText.includes('nd-story-preview')) found.push(rule.cssText)
      } else if ('cssRules' in rule) walk((rule as CSSGroupingRule).cssRules)
    }
  }
  for (const sheet of Array.from(document.styleSheets)) {
    try {
      walk(sheet.cssRules)
    } catch {
      // A sheet from elsewhere cannot be read; there are none under the app's CSP.
    }
  }
  const root = getComputedStyle(document.documentElement)
  const fonts = ['--font-serif', '--font-sans', '--font-mono', '--radius-sm'].map((n) => `${n}:${root.getPropertyValue(n)}`).join(';')
  // Light colours whatever the app's theme: a preview shows the page as readers see it.
  return `:root{${fonts};--color-ink:#1d2321;--color-soft:#46524f;--color-faint:#5c6966;--color-accent:#0b5d57;--color-sunken:#eef0ee;--color-line:#d9dedb;--color-warn-wash:#fbf1dc}\n${found.join('\n')}`
}

/** A plain page like a typical news theme, with the editor's reading styles. The real theme is on the site. */
function page(title: string, body: string, featured: Media | null) {
  const hero = featured ? `<img class="hero" src="${mediaFile(featured.id, 'full')}" alt="${escape(featured.altText)}">` : ''
  return `<!doctype html><html><head><meta charset="utf-8"><meta name="viewport" content="width=device-width"><style>${readingStyles()}
body{margin:0;color:#1d2321;background:#fff;font-family:var(--font-serif)}
main{max-width:42rem;margin:0 auto;padding:2rem 1.25rem}
h1{font-size:2.1rem;line-height:1.35;margin:0 0 1rem}
img{max-width:100%;height:auto}.hero{width:100%;margin-bottom:1.5rem}
</style></head><body><main><h1 dir="auto">${escape(title)}</h1>${hero}<div dir="auto" class="nd-story-preview">${body}</div></main></body></html>`
}

export function PreviewDialog({ post, title, content, featured, profile, onClose }: { post: FullPost; title: string; content: string; featured: Media | null; profile: Profile; onClose: () => void }) {
  const [width, setWidth] = useState<Width>('desktop')
  const html = useMemo(() => page(headline(title), renderStory(content, (src) => imageUrl(profile, src)), featured), [title, content, featured, profile])
  const onSite = post.wpId > 0 && (post.remoteStatus === 'publish' && isWebUrl(post.link) ? post.link : `${profile.siteUrl}/?p=${post.wpId}&preview=true`)
  return (
    <Modal onClose={onClose} label="Preview" className="m-auto h-[calc(100dvh-2rem)] max-h-none w-[calc(100vw-2rem)] max-w-none rounded-lg">
      <div className="flex h-full flex-col">
        <div className="flex flex-wrap items-center gap-x-6 gap-y-2 border-b border-line px-4 py-2">
          <h2 className="font-serif text-lg font-bold">Preview</h2>
          <RadioGroup
            inline
            legend="Screen"
            options={[
              { value: 'desktop', label: 'Computer' },
              { value: 'tablet', label: 'Tablet' },
              { value: 'phone', label: 'Phone' },
            ]}
            value={width}
            onChange={setWidth}
          />
          {onSite && isWebUrl(onSite) && (
            <a href={onSite} target="_blank" rel="noopener noreferrer" className="text-accent underline underline-offset-3">
              Open on the site <Icon name="external-link" />
              <span className="sr-only">(new tab)</span>
            </a>
          )}
          <IconButton icon="times" label="Close preview" onClick={onClose} className="ms-auto" />
        </div>
        <div className="flex-1 overflow-auto bg-sunken p-4">
          {/* Same origin, so pictures load with the session; no scripts can run in it. */}
          <iframe title="Story preview" sandbox="allow-same-origin" srcDoc={html} className="mx-auto block h-full min-h-[70vh] rounded-md bg-white shadow-float" style={{ width: widths[width], maxWidth: '100%' }} />
        </div>
      </div>
    </Modal>
  )
}
