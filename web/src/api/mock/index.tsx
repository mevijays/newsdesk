import type { Hooks } from './newsroom'
import { drawImage, imageSeeds } from './seed'
import { createMockFetch, type Flag, type Scenario } from './server'

const KEY = 'newsdesk.mock'

// <img> and frames do not go through fetch, so the pretend service's pictures are swapped for blob
// addresses as they are put into the page. Images not kept here are drawn as placeholders.
const files = new Map<string, { blob: Blob; url: string }>()

function keep(path: string, body: Blob | string) {
  const blob = typeof body === 'string' ? new Blob([body], { type: 'image/svg+xml' }) : body
  const old = files.get(path)
  if (old) URL.revokeObjectURL(old.url)
  files.set(path, { blob, url: URL.createObjectURL(blob) })
}

function placeholder(label: string) {
  let hue = 0
  for (const c of label) hue = (hue * 31 + c.charCodeAt(0)) % 360
  const svg = `<svg xmlns="http://www.w3.org/2000/svg" width="1200" height="800"><rect width="1200" height="800" fill="hsl(${hue} 45% 55%)"/><circle cx="900" cy="230" r="110" fill="hsl(${hue} 70% 80%)"/><path d="M0 600 Q300 420 600 580 T1200 520 V800 H0 Z" fill="hsl(${hue} 40% 30%)"/></svg>`
  return `data:image/svg+xml,${encodeURIComponent(svg)}`
}

function pictureFor(src: string): string | null {
  if (!src.includes('/api/')) return null
  const url = new URL(src, location.origin)
  if (url.origin !== location.origin) return null
  const kept = files.get(url.pathname)
  if (kept) return kept.url
  if (/^\/api\/(media|profiles)\//.test(url.pathname)) return placeholder(url.searchParams.get('url') ?? url.pathname)
  return null
}

const rewriteHtml = (html: string) => html.replace(/(src=["'])(\/api\/[^"']+)/g, (m, start: string, src: string) => {
  const real = pictureFor(src.replace(/&amp;/g, '&'))
  return real ? start + real : m
})

function patchPictures() {
  const setAttribute = Element.prototype.setAttribute
  Element.prototype.setAttribute = function (name: string, value: string) {
    if (this instanceof HTMLImageElement && name === 'src') value = pictureFor(value) ?? value
    if (this instanceof HTMLIFrameElement && name === 'srcdoc') value = rewriteHtml(value)
    setAttribute.call(this, name, value)
  }
  for (const [proto, prop, fix] of [
    [HTMLImageElement.prototype, 'src', (v: string) => pictureFor(v) ?? v],
    [HTMLIFrameElement.prototype, 'srcdoc', rewriteHtml],
  ] as const) {
    const d = Object.getOwnPropertyDescriptor(proto, prop)!
    Object.defineProperty(proto, prop, { ...d, set(v: string) { d.set!.call(this, fix(v)) } })
  }
}

function keepSeeds(profileIds: string[]) {
  for (const pid of profileIds) imageSeeds.forEach((seed, i) => keep(`/api/media/${pid}.m${i + 1}/file`, drawImage(seed)))
}

async function bitmap(blob: Blob) {
  const img = new Image()
  const url = URL.createObjectURL(blob)
  img.src = url
  await img.decode()
  URL.revokeObjectURL(url)
  return img
}

const hooks: Hooks = {
  storeImage: keep,
  readImage: async (body) => {
    try {
      const img = await bitmap(body)
      const hash = await crypto.subtle.digest('SHA-256', await body.arrayBuffer())
      const sha256 = [...new Uint8Array(hash)].map((b) => b.toString(16).padStart(2, '0')).join('')
      return { width: img.naturalWidth, height: img.naturalHeight, sha256 }
    } catch {
      return null
    }
  },
  editImage: async (from, to, edit) => {
    const kept = files.get(from)
    if (!kept) return null
    const img = await bitmap(kept.blob)
    const turned = edit.rotate === 90 || edit.rotate === 270
    const [w, h] = turned ? [img.naturalHeight, img.naturalWidth] : [img.naturalWidth, img.naturalHeight]
    const crop = edit.crop ?? { x: 0, y: 0, width: w, height: h }
    const f = edit.maxSide ? Math.min(1, edit.maxSide / Math.max(crop.width, crop.height)) : 1
    const out = new OffscreenCanvas(Math.round(crop.width * f), Math.round(crop.height * f))
    const g = out.getContext('2d')!
    g.scale(f, f)
    g.translate(-crop.x, -crop.y)
    g.translate(w / 2, h / 2)
    g.rotate(((edit.rotate ?? 0) * Math.PI) / 180)
    g.drawImage(img, -img.naturalWidth / 2, -img.naturalHeight / 2)
    keep(to, await out.convertToBlob({ type: 'image/jpeg', quality: 0.9 }))
    return { width: out.width, height: out.height }
  },
}

/** Answers /api calls in the browser. ?mock=NAME[,FLAG...] starts a scenario; a reload keeps its state. */
export function installMock() {
  const url = new URL(location.href)
  const [scenario, ...flags] = (url.searchParams.get('mock') ?? '').split(',').filter(Boolean) as [Scenario?, ...Flag[]]
  if (scenario) {
    sessionStorage.removeItem(KEY)
    url.searchParams.delete('mock')
    history.replaceState(null, '', url)
  }
  const mock = createMockFetch({
    scenario,
    flags,
    hooks,
    saved: sessionStorage.getItem(KEY),
    onChange: (state) => sessionStorage.setItem(KEY, state),
  })
  const real = window.fetch
  window.fetch = (input, init) => (String(input).startsWith('/api/') ? mock(input, init) : real(input, init))
  patchPictures()
  keepSeeds(['p-harbour', 'p-hindi', 'p-valley', 'p-offline'])
}

/** Stands in for the approval page on the user's WordPress site. */
export function MockSite() {
  const q = new URLSearchParams(location.search)
  const manual = q.get('mode') === 'manual'
  if (q.get('mode') === 'code')
    return (
      <main className="mx-auto max-w-lg space-y-4 p-10">
        <h1 className="text-2xl font-bold">Pretend NewsDesk page in WordPress (mock)</h1>
        <p>
          Your connection code: <code className="block p-3 text-lg break-all">{`newsdesk1.${btoa(`https://${q.get('host')}/`).replace(/=+$/, '')}.mockmockmock`}</code>
        </p>
      </main>
    )
  return (
    <main className="mx-auto max-w-lg space-y-4 p-10">
      <h1 className="text-2xl font-bold">Pretend WordPress site (mock)</h1>
      <p>On a real site you sign in here and approve NewsDesk.</p>
      {manual ? (
        <p>
          Your new password for NewsDesk is: <code className="block p-3 text-lg">abcd EFGH 1234 ijkl MNOP 5678</code>
        </p>
      ) : (
        <p>Go back to the NewsDesk tab. The mock answers by itself after a few seconds.</p>
      )}
    </main>
  )
}
