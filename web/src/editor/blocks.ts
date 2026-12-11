// WordPress block markup: finding blocks in a story and writing block comments.

export interface Block {
  /** Without the "core/" prefix: "paragraph", "acme/live-score". */
  name: string
  /** The JSON text of the opening comment, or "". */
  json: string
  /** The whole block, comments included. */
  source: string
  /** What is between the comments. Empty for a self-closing block. */
  inner: string
  children: Piece[]
  selfClosing: boolean
  /** The closing comment is missing or belongs to another block. */
  broken: boolean
}

/** HTML between blocks. */
export interface Freeform {
  source: string
}

export type Piece = Block | Freeform

export const isBlock = (piece: Piece): piece is Block => 'name' in piece

interface OpenBlock {
  name: string
  json: string
  start: number
  innerStart: number
  children: Piece[]
  /** End of the last child. */
  at: number
}

const SPACE = '[ \\t\\n\\r\\f\\v]'

/** Splits a story into pieces whose sources, put together, are the story again, whatever it contains. */
export function scanBlocks(text: string): Piece[] {
  const marker = new RegExp(`<!--${SPACE}+(/?)wp:((?:[a-z][a-z0-9_-]*/)?[a-z][a-z0-9_-]*)${SPACE}+`, 'g')
  // As in HTML, and in WordPress since 6.9, the comment ends at the first "-->".
  const body = new RegExp(`^(\\{[^]*\\}${SPACE}+)?(/?)$`)
  let nextEnd = -1
  // The result is kept while it is ahead of us, so that many unfinished comments do not each search to the end.
  const commentEnd = (from: number) => {
    if (nextEnd < from) nextEnd = text.indexOf('-->', from) >>> 0
    return nextEnd
  }

  const root: OpenBlock = { name: '', json: '', start: 0, innerStart: 0, children: [], at: 0 }
  const open: OpenBlock[] = [root]
  const addFreeform = (parent: OpenBlock, end: number) => {
    if (end > parent.at) parent.children.push({ source: text.slice(parent.at, end) })
    parent.at = end
  }
  const close = (innerEnd: number, end: number, broken: boolean) => {
    const { name, json, start, innerStart, children } = addTail(open.pop()!, innerEnd)
    const parent = open.at(-1)!
    parent.children.push({
      name,
      json,
      children,
      broken,
      selfClosing: false,
      source: text.slice(start, end),
      inner: text.slice(innerStart, innerEnd),
    })
    parent.at = end
  }
  const addTail = (block: OpenBlock, end: number) => {
    addFreeform(block, end)
    return block
  }

  for (let m = marker.exec(text); m; m = marker.exec(text)) {
    const start = m.index
    const stop = commentEnd(marker.lastIndex)
    const parts = stop >= text.length ? null : body.exec(text.slice(marker.lastIndex, stop))
    if (!parts) continue
    const json = parts[1]?.trimEnd() ?? ''
    const selfClosing = !!parts[2]
    const end = stop + 3
    marker.lastIndex = end
    const name = m[2]!.replace(/^core\//, '')
    const parent = open.at(-1)!
    if (m[1]) {
      // A closing comment that closes nothing stays in the HTML around it.
      if (parent !== root) close(start, end, parent.name !== name || !!json || selfClosing)
    } else {
      addFreeform(parent, start)
      if (selfClosing) {
        parent.children.push({ name, json, children: [], broken: false, selfClosing, source: text.slice(start, end), inner: '' })
        parent.at = end
      } else {
        open.push({ name, json, start, innerStart: end, children: [], at: end })
      }
    }
  }
  while (open.length > 1) close(text.length, text.length, true)
  return addTail(root, text.length).children
}

/** The attributes of a block, or null if the text is not a JSON object. */
export function parseJson(json: string): Record<string, unknown> | null {
  if (!json) return {}
  try {
    const value: unknown = JSON.parse(json)
    return value && typeof value === 'object' && !Array.isArray(value) ? (value as Record<string, unknown>) : null
  } catch {
    return null
  }
}

/** Writes attributes so that nothing in them can end the comment, as WordPress does. */
export function writeJson(attrs: Record<string, unknown>): string {
  const text = JSON.stringify(attrs)
  if (text === '{}') return ''
  const unicode = (s: string) => [...s].map((c) => '\\u' + c.charCodeAt(0).toString(16).padStart(4, '0')).join('')
  return text.replace(/\\\\|\\"|--|[<>&]/g, (s) => unicode(s === '\\\\' ? '\\' : s === '\\"' ? '"' : s))
}

export const wrapBlock = (name: string, json: string, inner: string) =>
  `<!-- wp:${name} ${json && json + ' '}-->\n${inner}\n<!-- /wp:${name} -->`
