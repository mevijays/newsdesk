import { describe, expect, it } from 'vitest'
import { formatSite, fromSiteInput, localTimeIfDifferent, quickTimes, siteWhen, toSiteInput, zoneName } from './siteTime'

const kolkata = { timezone: 'Asia/Kolkata', gmtOffset: 5.5 }
const newYork = { timezone: 'America/New_York', gmtOffset: -5 }
const fixed = { timezone: '', gmtOffset: 5.75 }
const utc = (value: string, clock: typeof kolkata) => fromSiteInput(value, clock)?.toISOString()

describe('the site clock', () => {
  it.each([
    [kolkata, '2026-12-11T06:00', '2026-12-11T00:30:00.000Z'],
    [newYork, '2026-12-11T06:00', '2026-12-11T11:00:00.000Z'],
    [newYork, '2026-07-01T06:00', '2026-07-01T10:00:00.000Z'],
    [fixed, '2026-12-11T06:00', '2026-12-11T00:15:00.000Z'],
    [{ timezone: 'Not/AZone', gmtOffset: -3 }, '2026-12-11T22:00', '2026-12-12T01:00:00.000Z'],
  ])('%o shows %s at %s', (clock, shown, moment) => {
    expect(utc(shown, clock)).toBe(moment)
    expect(toSiteInput(moment, clock)).toBe(shown)
  })

  it('handles the days when clocks change', () => {
    // 2:30 does not exist on 8 March 2026 in New York, and 1:30 exists twice on 1 November.
    expect(toSiteInput(fromSiteInput('2026-03-08T02:30', newYork)!, newYork)).toBe('2026-03-08T03:30')
    expect(utc('2026-03-08T03:30', newYork)).toBe('2026-03-08T07:30:00.000Z')
    expect(utc('2026-03-08T01:30', newYork)).toBe('2026-03-08T06:30:00.000Z')
    expect(utc('2026-11-01T01:30', newYork)).toBe('2026-11-01T05:30:00.000Z')
    expect(utc('2026-11-01T02:30', newYork)).toBe('2026-11-01T07:30:00.000Z')
  })

  it('refuses what is not a date', () => {
    for (const bad of ['', '2026-13-01T10:00', 'tomorrow', '2026-12-11']) expect(fromSiteInput(bad, kolkata)).toBeNull()
  })

  it('names days by the site, not by this computer', () => {
    const now = Date.parse('2026-12-10T20:00:00Z') // already 11 December in Kolkata
    expect(siteWhen('2026-12-10T19:00:00Z', kolkata, now)).toMatch(/^today, 0?0?:?.*30/)
    expect(siteWhen('2026-12-10T10:00:00Z', kolkata, now)).toMatch(/^yesterday, 0?3:30|^yesterday, 15:30/)
    expect(siteWhen('2026-12-12T00:30:00Z', kolkata, now)).toMatch(/^tomorrow, 0?6:00/)
    expect(siteWhen('2026-12-14T00:30:00Z', kolkata, now)).toMatch(/Mon.*6:00/)
    expect(siteWhen('2024-01-01T00:30:00Z', kolkata, now)).toMatch(/2024/)
  })

  it('names the zone', () => {
    expect(zoneName(kolkata)).toBe('Asia/Kolkata')
    expect(zoneName(newYork)).toBe('America/New York')
    expect(zoneName(fixed)).toBe('UTC+5:45')
    expect(zoneName({ timezone: '', gmtOffset: -3 })).toBe('UTC−3')
    expect(formatSite('2026-12-11T00:15:00Z', fixed, 'time')).toMatch(/6:00/)
  })

  it('gives the local time only when it differs', () => {
    const at = new Date('2026-12-11T00:30:00Z')
    const here = { timezone: '', gmtOffset: -at.getTimezoneOffset() / 60 }
    expect(localTimeIfDifferent(at, here)).toBeNull()
    expect(localTimeIfDifferent(at, { ...here, gmtOffset: here.gmtOffset + 1 })).toMatch(/Dec/)
  })
})

describe('quick times', () => {
  it('offers only times ahead, by the site clock', () => {
    const evening = Date.parse('2026-12-10T13:00:00Z') // Thursday 18:30 in Kolkata
    expect(quickTimes(kolkata, evening)).toEqual([
      { label: 'In an hour', value: '2026-12-10T19:30' },
      { label: 'Tomorrow 6:00', value: '2026-12-11T06:00' },
      { label: 'Tomorrow 9:00', value: '2026-12-11T09:00' },
      { label: 'Monday 6:00', value: '2026-12-14T06:00' },
    ])
  })
  it('does not offer Monday twice', () => {
    const sunday = Date.parse('2026-12-13T05:00:00Z')
    expect(quickTimes(kolkata, sunday).map((q) => q.label)).not.toContain('Monday 6:00')
    const monday = Date.parse('2026-12-14T05:00:00Z')
    expect(quickTimes(kolkata, monday).find((q) => q.label === 'Monday 6:00')?.value).toBe('2026-12-21T06:00')
  })
})
