import { describe, expect, it } from 'vitest'
import counts from './fixtures/countwords.json'
import { plainText, storyStats } from './text'
import { fixtures } from './testing'

// Expected counts come from countWords(plainText()) in internal/store/text.go.
describe('word count matches the Go service', () => {
  it.each(Object.entries(counts.fixtures))('%s', (name, words) => {
    expect(storyStats(fixtures[name]!).words).toBe(words)
  })
  it.each(counts.samples as [string, number][])('%j', (text, words) => {
    expect(storyStats(text).words).toBe(words)
  })
})

describe('storyStats', () => {
  it('counts characters as code points and rounds reading time', () => {
    // As in Go, an emoji alone is not a word.
    expect(storyStats('<p>नमस्ते 😀</p>')).toEqual({ words: 1, characters: 8, readingMinutes: 1 })
    expect(storyStats('')).toEqual({ words: 0, characters: 0, readingMinutes: 0 })
    expect(storyStats(`<p>${'word '.repeat(500)}</p>`).readingMinutes).toBe(3)
  })

  it('gives plain text with a line between blocks', () => {
    expect(plainText('<!-- wp:paragraph -->\n<p>One &amp; <b>two</b></p>\n<!-- /wp:paragraph -->\n\n<h2>Three</h2>')).toBe('One & two\n\nThree')
  })
})
