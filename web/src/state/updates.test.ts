import { expect, it } from 'vitest'
import { releaseLabel, releasePage } from './updates'

const status = { enabled: true, current: '1.0.0', latest: '1.4.0', dismissed: false }

it('names a release by its version, and by its title when that says more', () => {
  expect(releaseLabel({ ...status, name: 'NewsDesk 1.4' })).toBe('1.4.0')
  expect(releaseLabel({ ...status, name: 'v1.4.0' })).toBe('1.4.0')
  expect(releaseLabel({ ...status, name: '' })).toBe('1.4.0')
  expect(releaseLabel({ ...status, name: 'Monsoon edition' })).toBe('1.4.0 (Monsoon edition)')
  expect(releaseLabel({ ...status, name: 'NewsDesk 1.4 – हिंदी सुधार' })).toBe('1.4.0 (NewsDesk 1.4 – हिंदी सुधार)')
})

it('links only to GitHub', () => {
  expect(releasePage({ ...status, url: 'https://github.com/o/n/releases/tag/v1.4.0' })).toBe('https://github.com/o/n/releases/tag/v1.4.0')
  for (const url of ['https://github.com.evil.example/x', 'http://github.com/o/n/releases', 'javascript:alert(1)', undefined])
    expect(releasePage({ ...status, url })).toBeUndefined()
})
