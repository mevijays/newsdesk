import { diffArrays } from 'diff'

export interface Piece {
  text: string
  changed: boolean
}

export interface Comparison {
  /** The first text, with what the second lacks marked. */
  left: Piece[]
  /** The second text, with what the first lacks marked. */
  right: Piece[]
  same: boolean
}

/**
 * Whole words with the spaces after them. Vowel signs and joiners belong to their word,
 * so Hindi is compared word by word too. Punctuation stands alone, so "शहर," equals "शहर".
 */
export const words = (text: string) => text.match(/[\p{L}\p{M}\p{N}‌‍'’_-]+\s*|\s+|[^\s]\s*/gu) ?? []

const join = (pieces: Piece[]) =>
  pieces.reduce<Piece[]>((all, p) => {
    const last = all.at(-1)
    if (last && last.changed === p.changed) last.text += p.text
    else all.push({ ...p })
    return all
  }, [])

/** Compares by words. Very long and very different texts are marked as changed as a whole. */
export function compareWords(a: string, b: string): Comparison {
  if (a === b) return { left: [{ text: a, changed: false }], right: [{ text: b, changed: false }], same: true }
  const changes = diffArrays(words(a), words(b), { comparator: (x, y) => x.trim() === y.trim(), timeout: 1500 })
  if (!changes) return { left: [{ text: a, changed: true }], right: [{ text: b, changed: true }], same: false }
  const left: Piece[] = []
  const right: Piece[] = []
  let oldAt = 0
  const oldWords = words(a)
  for (const c of changes) {
    if (c.added) right.push({ text: c.value.join(''), changed: true })
    else if (c.removed) {
      left.push({ text: c.value.join(''), changed: true })
      oldAt += c.count
    } else {
      // With the comparator, an unchanged run carries the new text's spacing; each side keeps its own.
      left.push({ text: oldWords.slice(oldAt, oldAt + c.count).join(''), changed: false })
      right.push({ text: c.value.join(''), changed: false })
      oldAt += c.count
    }
  }
  const same = !changes.some((c) => c.added || c.removed)
  return { left: join(left), right: join(right), same }
}
