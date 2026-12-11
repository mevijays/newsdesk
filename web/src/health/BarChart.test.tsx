import { act, render, screen, waitFor } from '@testing-library/react'
import { beforeEach, expect, it, vi } from 'vitest'
import type { SiteUser } from '../api/types'
import { BarChart } from './BarChart'
import { byPresence, dayLabel, presence } from './words'

const made: { config: any; destroyed: boolean }[] = []
vi.mock('./chartjs', () => ({
  Chart: class {
    entry: { config: any; destroyed: boolean }
    constructor(_: HTMLCanvasElement, config: any) {
      this.entry = { config, destroyed: false }
      made.push(this.entry)
    }
    destroy() {
      this.entry.destroyed = true
    }
  },
}))

beforeEach(() => {
  made.length = 0
  vi.stubGlobal('ResizeObserver', class {})
})

const bars = [
  { label: 'Asha Menon', value: 4 },
  { label: 'क्षितिज द्विवेदी, वरिष्ठ संवाददाता लखनऊ', value: 9 },
]

it('draws the chart and keeps every number in a table', async () => {
  render(<BarChart caption="Published by author" labelHeading="Author" bars={bars} horizontal empty="None" />)
  await waitFor(() => expect(made).toHaveLength(1))
  const { config } = made[0]!
  expect(config.data.labels).toEqual(['Asha Menon', 'क्षितिज द्विवेदी, वरिष्ठ संवाददाता लखनऊ'])
  expect(config.data.datasets[0].data).toEqual([4, 9])
  expect(config.options.indexAxis).toBe('y')
  // Long names are shortened on the axis and given whole in the tooltip.
  const short: string = config.options.scales.y.ticks.callback(0, 1)
  expect(short.endsWith('…') && bars[1]!.label.startsWith(short.slice(0, -1))).toBe(true)
  expect(short).not.toMatch(/\u094d…$/) // never ends in the middle of a conjunct
  expect(config.options.scales.y.ticks.callback(0, 0)).toBe('Asha Menon')
  expect(config.options.plugins.tooltip.callbacks.title([{ dataIndex: 1 }])).toBe(bars[1]!.label)

  expect(screen.getByRole('img', { name: 'Bar chart. Highest: क्षितिज द्विवेदी, वरिष्ठ संवाददाता लखनऊ, 9. Every value is in the table that follows.' })).toBeInTheDocument()
  expect(screen.getByRole('row', { name: 'Asha Menon 4' })).toBeInTheDocument()
})

it('draws again in the colours of the other theme', async () => {
  render(<BarChart caption="Per day" labelHeading="Day" bars={bars} empty="None" />)
  await waitFor(() => expect(made).toHaveLength(1))
  act(() => void (document.documentElement.dataset.theme = 'dark'))
  await waitFor(() => expect(made).toHaveLength(2))
  expect(made[0]!.destroyed).toBe(true)
  expect(made[1]!.config.options.indexAxis).toBe('x')
})

it('says so instead of drawing empty bars', () => {
  render(<BarChart caption="Per day" labelHeading="Day" bars={[{ label: 'Mon', value: 0 }]} empty="No stories were published." />)
  expect(screen.getByText('No stories were published.')).toBeVisible()
  expect(screen.queryByRole('img')).not.toBeInTheDocument()
})

it('names days in the site calendar', () => {
  expect(dayLabel('2026-12-06', 7)).toMatch(/Sun.*6.*Dec|Sun.*Dec.*6/)
  expect(dayLabel('2026-12-06', 30)).not.toMatch(/Sun/)
})

it('calls someone online when seen in the last five minutes', () => {
  const now = Date.parse('2026-12-11T10:00:00Z')
  const clock = { timezone: 'Asia/Kolkata', gmtOffset: 5.5 }
  const user = (id: number, lastSeen: string | null, loginAt: string | null = null): SiteUser => ({
    id,
    displayName: `U${id}`,
    roles: [],
    avatarUrl: '',
    lastSeen,
    loginAt,
    sessions: 1,
  })
  expect(presence(user(1, '2026-12-11T09:55:00Z'), clock, now)).toEqual({ online: true, text: 'Online now' })
  expect(presence(user(2, '2026-12-11T09:54:59Z'), clock, now).online).toBe(false)
  expect(presence(user(3, null, '2026-12-11T08:00:00Z'), clock, now).text).toMatch(/^Signed in, last seen today/)
  expect(byPresence([user(1, '2026-12-11T08:00:00Z'), user(2, '2026-12-11T09:59:00Z'), user(3, null)]).map((u) => u.id)).toEqual([2, 1, 3])
})
