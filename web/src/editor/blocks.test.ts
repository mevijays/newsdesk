import { describe, expect, it } from 'vitest'
import { isBlock, parseJson, scanBlocks, writeJson, type Piece } from './blocks'
import { parseStory, writeStory } from './convert'
import cases from './fixtures/parse-blocks.json'
import { storySchema } from './schema'
import { edit, fresh, load } from './testing'

type Tree = [string, unknown, Tree][]
const tree = (pieces: Piece[]): Tree =>
  pieces.filter(isBlock).map((b) => [b.name.includes('/') ? b.name : `core/${b.name}`, b.json ? parseJson(b.json) : [], tree(b.children)])
const same = (pieces: Piece[], text: string) => expect(pieces.map((p) => p.source).join('')).toBe(text)

/** A small seeded generator, so a failure can be repeated. */
function random(seed: number) {
  return () => ((seed = (seed * 1103515245 + 12345) % 2 ** 31) / 2 ** 31)
}

const TEXT = ['', 'plain', '<p>पैरा</p>', '  ', '&nbsp;&amp;', '😀', '\r\n', '\n\n', '<!-- note -->', '<!--more-->', '-->', '<!-- wp:', '}', '{"x":1} -->']
const NAMES = ['paragraph', 'heading', 'list', 'list-item', 'quote', 'group', 'acme/widget', 'image']

function story(rnd: () => number, depth = 0): string {
  let out = ''
  const n = Math.floor(rnd() * 4)
  for (let i = 0; i < n; i++) {
    const pick = <T,>(a: T[]) => a[Math.floor(rnd() * a.length)]!
    out += pick(TEXT)
    const name = pick(NAMES)
    const json = rnd() < 0.4 ? ` ${writeJson({ a: pick(TEXT), level: 2 })}` : ''
    const r = rnd()
    if (r < 0.15) out += `<!-- wp:${name}${json} /-->`
    else if (r < 0.25) out += `<!-- wp:${name}${json} -->${pick(TEXT)}` // never closed
    else if (r < 0.3) out += `<!-- /wp:${name} -->` // stray closer
    else out += `<!-- wp:${name}${json} -->\n${depth < 4 ? story(rnd, depth + 1) : pick(TEXT)}\n<!-- /wp:${rnd() < 0.1 ? pick(NAMES) : name} -->`
  }
  return out
}

describe('scanBlocks', () => {
  // Expected trees come from parse_blocks() in WordPress 7.2 (fixtures/parse-blocks.json). WordPress 6.8 differs only on
  // "-->" inside the JSON, which it still reads as part of the block; both keep the bytes.
  it.each(cases as [string, Tree][])('reads %j as WordPress does', (text, expected) => {
    const pieces = scanBlocks(text)
    same(pieces, text)
    expect(tree(pieces)).toEqual(expected)
  })

  it('keeps any random story byte for byte, also after a block is rewritten', () => {
    const rnd = random(7)
    const schema = storySchema()
    for (let i = 0; i < 400; i++) {
      const text = story(rnd)
      same(scanBlocks(text), text)
      const parsed = parseStory(text, schema)
      expect(writeStory(parsed, parsed)).toBe(text)
      parsed.doc.forEach((node, _, index) => {
        if (node.type.name !== 'locked') expect(() => edit(text, index, fresh)).not.toThrow()
      })
    }
  })

  it('escapes JSON as WordPress does, so it cannot end the comment', () => {
    const json = writeJson({ a: 'x --> <b>&"\\' })
    expect(json).toBe('{"a":"x \\u002d\\u002d\\u003e \\u003cb\\u003e\\u0026\\u0022\\u005c"}')
    expect(parseJson(json)).toEqual({ a: 'x --> <b>&"\\' })
  })

  it('reads a story of 1 MB without slowing down with size', () => {
    const block = '<!-- wp:paragraph -->\n<p>यह <strong>एक</strong> पैरा है, with <a href="https://e.com">a link</a>.</p>\n<!-- /wp:paragraph -->\n\n'
    // Compares two sizes, so that a busy computer does not matter: four times the
    // text should take about four times as long (an earlier bug made 1 MB take 10 s).
    const best = (size: number) => {
      const text = block.repeat(Math.ceil(size / block.length))
      let took = Infinity
      for (let i = 0; i < 3; i++) {
        const start = performance.now()
        const story = load(text)
        const out = writeStory(story, story)
        took = Math.min(took, performance.now() - start)
        expect(out).toBe(text)
      }
      return took
    }
    const small = best(2 ** 18)
    const large = best(2 ** 20)
    expect(large / small).toBeLessThan(10)
  }, 60_000)

  it('reads an unclosed 1 MB comment quickly', () => {
    const text = '<!-- wp:paragraph {"a":1'.repeat(40000)
    const start = performance.now()
    same(scanBlocks(text), text)
    expect(performance.now() - start).toBeLessThan(1000)
  })
})
