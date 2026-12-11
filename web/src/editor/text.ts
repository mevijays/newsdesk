// Plain text and word counts, with the same rules as internal/store/text.go, so that the counts here and in
// the service agree. Plain text keeps a line between blocks so that it stays readable.

/** Elements that do not separate words: <b>W</b>ord is one word, while <li>one</li><li>two</li> is two. */
const INLINE = new Set(
  'a abbr b bdi bdo big cite code del dfn em font i ins kbd label mark q s samp small span strong sub sup time tt u var wbr'.split(' '),
)

/** The visible text of block markup, a blank line between blocks. Letters are not changed. */
export function plainText(content: string): string {
  let out = ''
  let s = content
  let quotes = true
  while (s) {
    const i = s.indexOf('<')
    if (i < 0) break
    out += s.slice(0, i)
    s = s.slice(i)
    if (s.startsWith('<!--')) {
      const end = s.indexOf('-->')
      s = end < 0 ? '' : s.slice(end + 3)
      continue
    }
    if (!/^<[a-zA-Z/!?]/.test(s)) {
      out += '<'
      s = s.slice(1)
      continue
    }
    let end = tagEnd(s, quotes)
    if (end < 0 && quotes) {
      // An unclosed quote. Quotes are ignored from here on, so broken markup is not scanned again for every tag.
      quotes = false
      end = tagEnd(s, quotes)
    }
    if (end < 0) break
    const name = /^\/?[a-zA-Z0-9-]*/.exec(s.slice(1, end))![0].toLowerCase()
    if (!INLINE.has(name.replace('/', ''))) out += '\n'
    s = s.slice(end)
    if (name === 'script' || name === 'style') {
      const close = s.toLowerCase().indexOf('</' + name)
      s = close < 0 ? '' : s.slice(close)
    }
  }
  out += s
  return decode(out)
    .split('\n')
    .map((line) => line.replace(/[\p{White_Space}]+/gu, ' ').trim())
    .filter(Boolean)
    .join('\n\n')
}

/** The index after the ">" that closes the tag at the start of s, or -1. With quotes, a ">" inside a quoted value does not count. */
function tagEnd(s: string, quotes: boolean): number {
  let quote = ''
  for (let i = 1; i < s.length; i++) {
    const c = s[i]!
    if (quote) {
      if (c === quote) quote = ''
    } else if (c === '>') return i + 1
    else if (quotes && (c === '"' || c === "'") && s[i - 1] === '=') quote = c
  }
  return -1
}

function decode(text: string): string {
  if (!text.includes('&')) return text
  const area = document.createElement('textarea')
  area.innerHTML = text.replace(/</g, '&lt;')
  return area.value
}

/** The Indic letters that exist both as one code point and as letter plus nukta, with the second form. */
export const NUKTA_FORMS: [string, string][] = [
  ['\u0929', '\u0928\u093c'], ['\u0931', '\u0930\u093c'], ['\u0934', '\u0933\u093c'],
  ['\u0958', '\u0915\u093c'], ['\u0959', '\u0916\u093c'], ['\u095a', '\u0917\u093c'], ['\u095b', '\u091c\u093c'],
  ['\u095c', '\u0921\u093c'], ['\u095d', '\u0922\u093c'], ['\u095e', '\u092b\u093c'], ['\u095f', '\u092f\u093c'],
  ['\u09dc', '\u09a1\u09bc'], ['\u09dd', '\u09a2\u09bc'], ['\u09df', '\u09af\u09bc'],
  ['\u0a33', '\u0a32\u0a3c'], ['\u0a36', '\u0a38\u0a3c'], ['\u0a59', '\u0a16\u0a3c'],
  ['\u0a5a', '\u0a17\u0a3c'], ['\u0a5b', '\u0a1c\u0a3c'], ['\u0a5e', '\u0a2b\u0a3c'],
]
const decomposed = new Map(NUKTA_FORMS)

/** Characters that change nothing a reader sees: soft hyphen, joiners, word joiner, byte order mark. */
export const INVISIBLE = /[\u00ad\u200c\u200d\u2060\ufeff]/

/**
 * One character as it is compared: invisible ones become "", precomposed letters with a nukta are decomposed and
 * control characters become a space, as in the service's search index.
 */
export function foldChar(c: string): string {
  if (INVISIBLE.test(c)) return ''
  if (/[\u0000-\u001f\u007f-\u009f]/.test(c) || (c.length === 1 && /[\ud800-\udfff]/.test(c))) return ' '
  return decomposed.get(c) ?? c
}

const fold = (text: string) => text.replace(/[^]/gu, foldChar)
const WORD = /[\p{L}\p{M}\p{N}\p{Co}]/u

/** Counts runs of letters, marks and digits between spaces: "covid-19" is one word, a lone dash none. */
export const countWords = (plain: string) => fold(plain).split(/[\p{White_Space}]+/u).filter((w) => WORD.test(w)).length

export function storyStats(content: string) {
  const plain = plainText(content)
  const words = countWords(plain)
  const characters = [...plain.replace(/\s+/g, ' ')].length
  return { words, characters, readingMinutes: characters ? Math.max(1, Math.round(words / 200)) : 0 }
}
