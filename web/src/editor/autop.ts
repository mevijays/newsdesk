// Classic-editor text has no <p> tags: WordPress adds them when it shows the story. This does the same:
// a blank line starts a paragraph, a single line break becomes <br />, text directly inside a block stays bare.

const BLOCKS = new Set(
  (
    'address area article aside blockquote caption col colgroup dd details div dl dt fieldset figcaption figure footer form ' +
    'h1 h2 h3 h4 h5 h6 header hgroup hr legend li map menu nav ol p pre section style summary table tbody td tfoot th thead tr ul'
  ).split(' '),
)
const TOKEN =
  /(<!--[^]*?-->|<(pre|script|style|textarea|svg)\b[^]*?<\/\2\s*>|<\/?[a-z](?:"[^"]*"|'[^']*'|[^"'>])*>)/gi
const LONE_SHORTCODE = /^\[([\w-]+)[^\]]*\](?:[^]*\[\/\1\])?$/
const BREAK = '\u0001'

export function autop(source: string): string {
  let out = ''
  let text = ''
  /** The block tag before the collected text, such as "<div", if the text follows it directly. */
  let opened = ''

  const flush = () => {
    const bare = opened && opened !== 'blockquote' && !/^[ \t]*\n\s*\n/.test(text)
    const parts = text.split(/\n\s*\n/).map((part) => part.trim())
    parts.filter(Boolean).forEach((part, i) => {
      const html = part.replace(/(<br\s*\/?>)?[ \t]*\n/gi, (all, br?: string) => (br ? all : '<br />\n'))
      out += (bare && i === 0) || LONE_SHORTCODE.test(part) ? html + '\n' : `<p>${html}</p>\n`
    })
    text = ''
  }

  let at = 0
  const normal = source.replace(/\r\n?/g, '\n')
  for (const m of normal.matchAll(TOKEN)) {
    text += normal.slice(at, m.index)
    at = m.index + m[0].length
    const name = /^<\/?([a-z][a-z0-9]*)/i.exec(m[0])?.[1]!.toLowerCase()
    const token = m[0].replaceAll('\n', BREAK)
    if (name && BLOCKS.has(name)) {
      flush()
      if (token[1] === '/') out = out.trimEnd()
      out += token
      opened = token[1] === '/' || /^(hr|col|area|pre|style)$/.test(name) ? '' : name
    } else {
      text += token
    }
  }
  text += normal.slice(at)
  flush()
  return out.replaceAll(BREAK, '\n').trim()
}
