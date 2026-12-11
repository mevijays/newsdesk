import { describe, expect, it } from 'vitest'
import { isBlock, scanBlocks } from './blocks'
import { fixtures, fresh, load, edit } from './testing'
import { writeStory } from './convert'

const roundTrip = (content: string) => {
  const story = load(content)
  return writeStory(story, story)
}

describe('every fixture', () => {
  it.each(Object.entries(fixtures))('%s comes back byte for byte', (_, content) => {
    expect(roundTrip(content)).toBe(content)
  })

  it.each(Object.entries(fixtures))('%s keeps the other blocks when one is rewritten', (_, content) => {
    const { doc } = load(content)
    doc.forEach((node, _offset, index) => {
      if (node.type.name === 'locked') return
      const out = edit(content, index, fresh)
      const before = scanBlocks(content).filter(isBlock)
      const after = scanBlocks(out).filter(isBlock)
      expect(after.map((b) => b.name)).toEqual(before.map((b) => b.name))
      const changed = after.filter((b, i) => b.source !== before[i]!.source)
      expect(changed.length).toBeLessThanOrEqual(1)
    })
  })
})

describe('which blocks can be edited', () => {
  const kinds = (content: string) => load(content).doc.children.map((n) => (n.type.name === 'locked' ? `locked:${n.attrs.name}` : n.type.name))

  it('knows the core blocks of the synthetic fixture', () => {
    expect(kinds(fixtures['synthetic-core-blocks.html']!)).toEqual([
      'heading',
      'paragraph',
      'orderedList',
      'bulletList',
      'quote',
      'quote',
      'image',
      'image',
      'gallery',
      'preformatted',
      'preformatted',
      'preformatted',
      'more',
      'separator',
      'embed',
      'tableBlock',
      'locked:shortcode',
      'locked:group',
    ])
  })

  it('locks what it does not fully understand', () => {
    expect(kinds(fixtures['synthetic-broken.html']!)).toEqual([
      'locked:',
      'locked:paragraph',
      // The stray closer and the block with "-->" in its JSON, which WordPress 7.2 reads as HTML.
      'locked:',
      'locked:paragraph',
      'locked:heading',
      'locked:paragraph',
    ])
  })
})
