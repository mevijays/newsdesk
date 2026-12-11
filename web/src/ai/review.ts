import { stories } from '../api/stories'
import type { AISuggestion } from '../api/types'
import type { StorySaver } from '../stories/saver'

export type SuggestionState = 'open' | 'accepted' | 'rejected' | 'outdated'
export type Item = AISuggestion & { state: SuggestionState }

export const KINDS: { kind: AISuggestion['kind']; label: string; plural: string }[] = [
  { kind: 'spelling', label: 'Spelling', plural: 'spelling suggestions' },
  { kind: 'grammar', label: 'Grammar', plural: 'grammar suggestions' },
  { kind: 'clarity', label: 'Clarity', plural: 'clarity suggestions' },
  { kind: 'style', label: 'Style', plural: 'style suggestions' },
]

/** The text with one suggestion applied, or null when the text no longer reads as it did. */
export function applyToText(text: string, s: Pick<AISuggestion, 'start' | 'end' | 'find' | 'replace'>): string | null {
  if (s.start < 0 || s.end > text.length || text.slice(s.start, s.end) !== s.find) return null
  return text.slice(0, s.start) + s.replace + text.slice(s.end)
}

/** Sets the state of the ids. */
export const mark = (items: Item[], ids: Iterable<string>, state: SuggestionState): Item[] => {
  const set = new Set(ids)
  return set.size ? items.map((i) => (set.has(i.id) ? { ...i, state } : i)) : items
}

/** Marks open suggestions of the headline that no longer match it as outdated. */
export function checkTitle(items: Item[], title: string): Item[] {
  const stale = items.filter((i) => i.key === 'title' && i.state === 'open' && applyToText(title, i) === null).map((i) => i.id)
  return mark(items, stale, 'outdated')
}

/** Moves offsets of the headline's other suggestions after one was applied there. */
export function shiftTitle(items: Item[], applied: AISuggestion): Item[] {
  const delta = applied.replace.length - (applied.end - applied.start)
  return items.map((i) => (i.key === 'title' && i.id !== applied.id && i.start >= applied.end ? { ...i, start: i.start + delta, end: i.end + delta } : i))
}

export const openOf = (items: Item[], kind?: string) => items.filter((i) => i.state === 'open' && (!kind || i.kind === kind))

/** The next open suggestion after id, wrapping round; null when none is left. */
export function nextOpen(items: Item[], id: string): string | null {
  const at = items.findIndex((i) => i.id === id)
  const order = [...items.slice(at + 1), ...items.slice(0, at)]
  return order.find((i) => i.state === 'open')?.id ?? null
}

/** Keeps the text as it is now in the story's history, before AI text goes in. Best effort: the change is undoable anyway. */
export async function keepBeforeAI(saver: StorySaver): Promise<void> {
  try {
    await saver.act((p) => stories.save(p.id, { revision: p.revision, reason: 'before_ai' }), true)
  } catch {
    // Not saved (the service is not answering): undo still brings the text back.
  }
}

/**
 * Replaces part of a text field the way typing would, so that the browser's own undo takes it back.
 * Returns false when the browser cannot; the caller then sets the value itself.
 */
export function typeInto(el: HTMLTextAreaElement | HTMLInputElement, start: number, end: number, text: string): boolean {
  el.focus()
  el.setSelectionRange(start, end)
  let ok = false
  try {
    ok = typeof document.execCommand === 'function' && document.execCommand('insertText', false, text)
  } catch {
    ok = false
  }
  return ok && el.value.slice(start, start + text.length) === text
}
