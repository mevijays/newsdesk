/** "https://example.com/news" becomes "example.com/news". */
export const siteAddress = (url: string) => url.replace(/^https?:\/\//i, '').replace(/\/+$/, '')

/** One or two initials, split by whole characters. One is enough when vowel signs or conjuncts make them wide. */
export function initials(name: string): string {
  // Brackets and other marks are not letters: "Test 7.2 (editor)" gives TE.
  const words = name.split(/\s+/).map((w) => w.replace(/[^\p{L}\p{M}\p{N}\p{Extended_Pictographic}\p{Emoji_Modifier}\u200d\ufe0f]/gu, '')).filter(Boolean)
  const picked = words.length > 1 ? [words[0]!, words[words.length - 1]!] : words
  const segmenter = new Intl.Segmenter(undefined, { granularity: 'grapheme' })
  const first = (w: string) => segmenter.segment(w)[Symbol.iterator]().next().value?.segment ?? ''
  const letters = picked.map(first)
  return ([...letters.join('')].length > 2 ? letters[0]! : letters.join('')).toLocaleUpperCase() || '?'
}

/** "today, 14:20", "yesterday, 09:05" or "12 Nov 2026". */
export function whenUsed(iso: string, now = new Date()): string {
  const d = new Date(iso)
  const midnight = (x: Date) => new Date(x.getFullYear(), x.getMonth(), x.getDate()).getTime()
  const days = Math.round((midnight(now) - midnight(d)) / 86_400_000)
  const time = d.toLocaleTimeString(undefined, { hour: '2-digit', minute: '2-digit' })
  if (days === 0) return `today, ${time}`
  if (days === 1) return `yesterday, ${time}`
  return d.toLocaleDateString(undefined, { day: 'numeric', month: 'short', year: 'numeric' })
}

export const longDate = (d = new Date()) =>
  d.toLocaleDateString(undefined, { weekday: 'long', day: 'numeric', month: 'long', year: 'numeric' })

/** Addresses from a remote site are untrusted: only web links may be opened. */
export const isWebUrl = (url: string) => /^https?:\/\//i.test(url)

/**
 * The language tag for text written by users, so screen readers read Hindi with a Hindi voice: "hi"
 * when most letters are Devanagari, else undefined (the page's English). Hinglish is in Latin letters.
 */
export function langOf(text: string): 'hi' | undefined {
  const devanagari = text.match(/[ऀ-ॿ]/g)?.length ?? 0
  const latin = text.match(/[a-z]/gi)?.length ?? 0
  return devanagari > latin ? 'hi' : undefined
}
