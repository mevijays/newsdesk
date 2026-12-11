import { describe, expect, it } from 'vitest'
import { authorCaps, editorCaps, user, writerCaps } from '../api/mock/data'
import { abilities, canReview } from './abilities'
import { nextColor, PROFILE_COLORS, safeColor } from './colors'
import { initials, isWebUrl, siteAddress, whenUsed } from './text'

const allowed = (caps: Record<string, boolean>) =>
  abilities(user('A', 'a', caps)).map((a) => `${a.allowed ? 'yes' : 'no'}:${a.id}`)

describe('abilities', () => {
  it('follows capabilities', () => {
    expect(allowed(editorCaps)).toEqual(['yes:publish', 'yes:upload', 'yes:review'])
    expect(allowed(authorCaps)).toEqual(['yes:publish', 'yes:upload'])
    expect(allowed(writerCaps)).toEqual(['yes:write', 'no:upload'])
    expect(allowed({ read: true })).toEqual(['no:write'])
    expect(allowed({ edit_posts: true, publish_posts: false })).toEqual(['yes:write', 'no:upload'])
  })

  it('says submit for review when the account cannot publish', () => {
    const text = abilities(user('A', 'a', writerCaps)).map((a) => a.text).join(' ')
    expect(text).toMatch(/submit them for review/)
    expect(text).toMatch(/cannot upload images/)
  })

  it('ignores role names', () => {
    const named = { ...user('A', 'a', writerCaps), roles: ['administrator'] }
    expect(abilities(named)[0]!.id).toBe('write')
    expect(canReview(named)).toBe(false)
  })

  it('needs both capabilities for review and survives missing data', () => {
    expect(canReview(user('A', 'a', { edit_others_posts: true }))).toBe(false)
    expect(canReview(user('A', 'a', null as never))).toBe(false)
  })
})

describe('text', () => {
  it('makes initials from whole characters', () => {
    expect(initials('Asha Kumari Menon')).toBe('AM')
    expect(initials('asha')).toBe('A')
    expect(initials('रवि शर्मा')).toBe('रश')
    expect(initials('Test 7.2 (editor)')).toBe('TE')
    expect(initials('(Desk)')).toBe('D')
    expect(initials('— —')).toBe('?')
    expect(initials('किशन राय')).toBe('कि')
    expect(initials('👩‍💻 x')).toBe('👩‍💻')
    expect(initials('  ')).toBe('?')
  })

  it('shortens addresses and refuses script links', () => {
    expect(siteAddress('https://example.com/news/')).toBe('example.com/news')
    expect(isWebUrl('https://example.com')).toBe(true)
    expect(isWebUrl('javascript:alert(1)')).toBe(false)
  })

  it('describes when a profile was used', () => {
    const now = new Date(2026, 11, 10, 9)
    expect(whenUsed(new Date(2026, 11, 10, 1).toISOString(), now)).toMatch(/^today/)
    expect(whenUsed(new Date(2026, 11, 9, 23).toISOString(), now)).toMatch(/^yesterday/)
    expect(whenUsed(new Date(2026, 10, 2).toISOString(), now)).toMatch(/2026/)
  })
})

it('picks an unused colour and replaces unsafe ones', () => {
  expect(nextColor([PROFILE_COLORS[0].value.toUpperCase()])).toBe(PROFILE_COLORS[1].value)
  expect(safeColor('url(x)')).toBe(PROFILE_COLORS[0].value)
})
