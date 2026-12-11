import { expect, it } from 'vitest'
import { compareWords, words } from './compare'

const marked = (pieces: { text: string; changed: boolean }[]) => pieces.filter((p) => p.changed).map((p) => p.text.trim())

it('keeps Hindi words whole', () => {
  expect(words('मुख्यमंत्री ने कहा, “बाढ़”')).toEqual(['मुख्यमंत्री ', 'ने ', 'कहा', ', ', '“', 'बाढ़', '”'])
})

it('marks whole words that differ', () => {
  const c = compareWords('बारिश से शहर में पानी भरा', 'तेज़ बारिश से शहर में पानी भर गया')
  expect(c.same).toBe(false)
  expect(marked(c.left)).toEqual(['भरा'])
  expect(marked(c.right)).toEqual(['तेज़', 'भर गया'])
  expect(c.left.map((p) => p.text).join('')).toBe('बारिश से शहर में पानी भरा')
  expect(c.right.map((p) => p.text).join('')).toBe('तेज़ बारिश से शहर में पानी भर गया')
})

it('ignores changed spacing', () => {
  const c = compareWords('one  two\nthree', 'one two three')
  expect(c.same).toBe(true)
  expect(c.left.map((p) => p.text).join('')).toBe('one  two\nthree')
})

it('says when nothing differs', () => {
  expect(compareWords('a', 'a')).toMatchObject({ same: true })
})
