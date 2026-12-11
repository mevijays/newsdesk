// Text with formatting, between HTML and the editor document.

import type { Fragment, Mark, Node as PmNode, Schema } from '@tiptap/pm/model'
import { escapeText, isElement, openTag, readAttrs, tagOf, type HtmlAttrs } from './html'

/** Every mark of the schema has these attributes, so that <b class="x"> is written back as <b class="x">. */
interface Format {
  tag: string
  html: HtmlAttrs | null
}

interface Run {
  kind: 'text' | 'break' | 'raw'
  text: string
  formats: Format[]
}

const tags = (list: string, mark: string) => list.split(' ').map((tag) => [tag, mark] as const)

/** Which mark of the schema stands for an element. */
export const MARK_OF_TAG: Partial<Record<string, string>> = Object.fromEntries([
  ...tags('a', 'link'),
  ...tags('strong b', 'bold'),
  ...tags('em i', 'italic'),
  ...tags('s del strike', 'strike'),
  ...tags('code', 'code'),
  ...tags('sub', 'subscript'),
  ...tags('sup', 'superscript'),
  ...tags('span mark abbr cite q small big ins u kbd samp var dfn time font tt bdi bdo data label', 'span'),
])

const BLOCK_TAGS = new Set(
  (
    'address article aside blockquote body center dd details dialog dir div dl dt fieldset figcaption figure footer form ' +
    'h1 h2 h3 h4 h5 h6 header hgroup hr legend li main menu nav ol optgroup p pre search section summary table tbody td ' +
    'tfoot th thead tr ul caption col colgroup'
  ).split(' '),
)
export const isBlockElement = (node: Node) => isElement(node) && BLOCK_TAGS.has(tagOf(node))

/**
 * Splits HTML into runs of equal formatting, or returns null if there is block HTML inside. What is neither text
 * nor known formatting, such as an inline image or a footnote mark, becomes a "raw" run that is kept as it is.
 */
export function readRuns(nodes: Iterable<Node>, keepSpace: boolean): Run[] | null {
  const runs: Run[] = []
  const walk = (list: Iterable<Node>, formats: Format[]): boolean => {
    for (const node of list) {
      if (node.nodeType === 3) {
        const text = keepSpace ? node.nodeValue!.replace(/\r\n?/g, '\n') : node.nodeValue!.replace(/ *[\t\n\r\f][ \t\n\r\f]*/g, ' ')
        if (text) runs.push({ kind: 'text', text, formats })
      } else if (node.nodeType === 8) {
        runs.push({ kind: 'raw', text: `<!--${node.nodeValue}-->`, formats })
      } else if (isElement(node)) {
        const tag = tagOf(node)
        const plain = node.attributes.length === 0
        if (BLOCK_TAGS.has(tag)) return false
        if (tag === 'br' && plain) runs.push({ kind: 'break', text: '', formats })
        else if (!MARK_OF_TAG[tag] || node.hasAttribute('data-fn') || (!node.firstChild && !plain))
          runs.push({ kind: 'raw', text: node.outerHTML, formats })
        else if (!walk(node.childNodes, [...formats, { tag, html: plain ? null : readAttrs(node) }])) return false
      }
    }
    return true
  }
  if (!walk(nodes, [])) return null
  return keepSpace ? runs : trimRuns(runs)
}

/** Removes white space that a browser does not show: at both ends and around line breaks. */
function trimRuns(runs: Run[]): Run[] {
  const strip = (list: Run[], edge: RegExp) => {
    let atEdge = true
    return list.flatMap((run) => {
      const text = atEdge && run.kind === 'text' ? run.text.replace(edge, '') : run.text
      if (run.kind === 'text' && !text) return []
      atEdge = run.kind === 'break'
      return [{ ...run, text }]
    })
  }
  return strip(strip(runs, /^ +/).reverse(), / +$/).reverse()
}

/** Equal for runs that mean the same, whatever the order in which their elements are nested. */
export function runsKey(runs: Run[]): string {
  const formatKey = ({ tag, html }: Format) =>
    openTag(tag, Object.fromEntries(Object.entries(html ?? {}).sort(([a], [b]) => (a < b ? -1 : 1))))
  const out: [string, string, string][] = []
  for (const { kind, text, formats } of runs) {
    const key = kind === 'break' ? '' : [...new Set(formats.map(formatKey))].sort().join('')
    const last = out.at(-1)
    if (kind === 'text' && last?.[0] === 'text' && last[2] === key) last[1] += text
    else out.push([kind, text, key])
  }
  return JSON.stringify(out)
}

export function runsToNodes(runs: Run[], schema: Schema): PmNode[] {
  return runs.map(({ kind, text, formats }) => {
    const marks = formats.reduce<readonly Mark[]>((set, f) => schema.marks[MARK_OF_TAG[f.tag]!]!.create({ ...f }).addToSet(set), [])
    if (kind === 'text') return schema.text(text, marks)
    return kind === 'break' ? schema.nodes.hardBreak!.create(null, null, marks) : schema.nodes.rawInline!.create({ source: text }, null, marks)
  })
}

export function readInline(nodes: Iterable<Node>, schema: Schema, keepSpace = false): PmNode[] | null {
  const runs = readRuns(nodes, keepSpace)
  return runs && runsToNodes(runs, schema)
}

/**
 * Writes text with as few elements as possible: the format that reaches furthest is the outer one.
 * A link is never cut in two because something else ends inside it.
 */
export function writeInline(content: Fragment, escape = escapeText): string {
  const nodes: PmNode[] = []
  content.forEach((node) => nodes.push(node))
  const isLink = (m: Mark) => m.type.name === 'link'

  const write = (from: number, to: number, done: readonly Mark[]): string => {
    let html = ''
    for (let i = from; i < to; ) {
      let best: Mark | null = null
      let end = i
      for (const mark of nodes[i]!.marks) {
        if (mark.isInSet(done)) continue
        let j = i + 1
        while (j < to && mark.isInSet(nodes[j]!.marks)) j++
        const cut = j < to && !isLink(mark) ? nodes[j]!.marks.find(isLink) : undefined
        if (cut && !cut.isInSet(done) && !cut.isInSet(nodes[i]!.marks)) while (cut.isInSet(nodes[j - 1]!.marks)) j--
        if (j > end) [best, end] = [mark, j]
      }
      if (best) {
        const { tag, html: attrs } = best.attrs as Format
        html += `${openTag(tag, attrs)}${write(i, end, [...done, best])}</${tag}>`
        i = end
      } else {
        const node = nodes[i++]!
        html += node.isText ? escape(node.text!) : node.type.name === 'hardBreak' ? '<br>' : String(node.attrs.source)
      }
    }
    return html
  }
  return write(0, nodes.length, [])
}
