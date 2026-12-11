import { describe, expect, it } from 'vitest'
import { ApiError } from '../api/client'
import { mockReview } from '../api/mock/ai'
import type { AIRewrite } from '../api/types'
import { readRewrite } from './api'
import { applyToText, checkTitle, mark, nextOpen, shiftTitle, type Item } from './review'

const done: AIRewrite = { text: 'नया पाठ 👍🏽', options: [], warnings: [], model: 'm' }

/** A response whose body arrives in the given byte pieces. */
function streamed(pieces: (string | Uint8Array)[]) {
  const enc = new TextEncoder()
  const body = new ReadableStream<Uint8Array>({
    start(c) {
      for (const p of pieces) c.enqueue(typeof p === 'string' ? enc.encode(p) : p)
      c.close()
    },
  })
  return new Response(body, { headers: { 'Content-Type': 'application/x-ndjson' } })
}

describe('rewrite stream reader', () => {
  it('passes chunks on as they come, even when lines and letters are split', async () => {
    const all = new TextEncoder().encode(`{"chunk":"नमस्ते "}\n{"chunk":"दुनिया 😀"}\n\n{"done":${JSON.stringify(done)}}\n`)
    // Cut in the middle of a Devanagari letter and of an emoji.
    const cuts = [5, 9, 23, 31, 40, all.length]
    const pieces: Uint8Array[] = []
    let at = 0
    for (const c of cuts) {
      pieces.push(all.slice(at, c))
      at = c
    }
    const chunks: string[] = []
    expect(await readRewrite(streamed(pieces), (c) => chunks.push(c))).toEqual(done)
    expect(chunks).toEqual(['नमस्ते ', 'दुनिया 😀'])
  })

  it('turns an error line into an error with its issue', async () => {
    const issue = {
      code: 'ai_timeout',
      severity: 'error' as const,
      title: 'The AI service took too long',
      detail: 'd',
      fix: 'f',
    }
    const chunks: string[] = []
    const err = await readRewrite(streamed([`{"chunk":"Half"}\n{"error":{"code":"ai_timeout","message":"d","issue":${JSON.stringify(issue)}}}\n`]), (c) =>
      chunks.push(c),
    ).catch((e) => e)
    expect(err).toBeInstanceOf(ApiError)
    expect(err).toMatchObject({ code: 'ai_timeout', issue })
    expect(chunks).toEqual(['Half'])
  })

  it('says so when the answer stops before the end', async () => {
    const err = await readRewrite(streamed(['{"chunk":"Half"}\n{"chu']), () => {}).catch((e) => e)
    expect(err).toMatchObject({ message: expect.stringMatching(/stopped before it was complete/) })
  })

  it('reads an answer that is not streamed', async () => {
    const res = new Response(`{"done":${JSON.stringify(done)}}`)
    expect(await readRewrite(res, () => {})).toEqual(done)
  })
})

const item = (over: Partial<Item>): Item => ({
  id: 's',
  key: 'title',
  start: 0,
  end: 0,
  find: '',
  replace: '',
  kind: 'spelling',
  reason: '',
  state: 'open',
  ...over,
})

describe('suggestions', () => {
  it('apply at the right place in English, Hindi and Hinglish, with emoji and vowel signs before them', () => {
    for (const [text, find, replace, want] of [
      ['😀 Goverment says the the plan', 'Goverment', 'Government', '😀 Government says the the plan'],
      ['👍🏽 सरकार ने घोशणा की', 'घोशणा', 'घोषणा', '👍🏽 सरकार ने घोषणा की'],
      ['Mantri ne kaha. Their is no dout', 'Their is', 'There is', 'Mantri ne kaha. There is no dout'],
    ] as const) {
      const start = text.indexOf(find)
      expect(applyToText(text, { start, end: start + find.length, find, replace })).toBe(want)
    }
  })

  it('refuses to apply when the text changed', () => {
    expect(applyToText('The Goverment', { start: 4, end: 13, find: 'Goverment', replace: 'Government' })).toBe('The Government')
    expect(applyToText('A Goverment', { start: 4, end: 13, find: 'Goverment', replace: 'Government' })).toBeNull()
    expect(applyToText('The', { start: 4, end: 13, find: 'Goverment', replace: 'x' })).toBeNull()
  })

  it('marks headline suggestions outdated after the headline changes, and moves later ones after one is applied', () => {
    const a = item({ id: 'a', start: 0, end: 3, find: 'Teh', replace: 'The' })
    const b = item({ id: 'b', start: 4, end: 13, find: 'goverment', replace: 'government' })
    expect(checkTitle([a, b], 'Teh goverment').map((i) => i.state)).toEqual(['open', 'open'])
    expect(checkTitle([a, b], 'The goverment').map((i) => i.state)).toEqual(['outdated', 'open'])
    const longer = shiftTitle(
      [item({ id: 'a', start: 0, end: 3, find: 'Teh', replace: 'Thee' }), b],
      item({ id: 'a', start: 0, end: 3, find: 'Teh', replace: 'Thee' }),
    )
    expect(longer[1]).toMatchObject({ start: 5, end: 14 })
    expect(applyToText('Thee goverment', longer[1]!)).toBe('Thee government')
  })

  it('moves to the next open suggestion', () => {
    const items = mark([item({ id: 'a' }), item({ id: 'b' }), item({ id: 'c' })], ['b'], 'rejected')
    expect(nextOpen(items, 'a')).toBe('c')
    expect(nextOpen(items, 'c')).toBe('a')
    expect(nextOpen(mark(items, ['a', 'c'], 'accepted'), 'c')).toBeNull()
  })
})

describe('mock review', () => {
  it('finds sample mistakes in English, Hindi and Hinglish at the right offsets', () => {
    const paragraphs = [
      { key: 'en', text: '😀 Officials recieved the the report.' },
      { key: 'hi', text: '👍🏽 अधिकारीयों ने घोशणा की।' },
      { key: 'hg', text: 'Mantri ne kaha. Their is no dout.' },
    ]
    const r = mockReview({ postId: '', language: 'auto', title: 'Goverment plan', paragraphs })
    const texts: Record<string, string> = { title: 'Goverment plan', ...Object.fromEntries(paragraphs.map((p) => [p.key, p.text])) }
    expect(r.suggestions.map((s) => s.find)).toEqual(['Goverment', 'recieved', 'the the', 'अधिकारीयों', 'घोशणा', 'Their is', 'dout'])
    for (const s of r.suggestions) expect(texts[s.key]!.slice(s.start, s.end)).toBe(s.find)
  })
})
