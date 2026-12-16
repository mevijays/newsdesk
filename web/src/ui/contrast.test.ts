import { describe, expect, it } from 'vitest'
import css from '../index.css?raw'
import { PROFILE_COLORS } from '../lib/colors'

const tokens = Object.fromEntries(
  [...css.matchAll(/--color-([\w-]+): light-dark\((#\w+), (#\w+)\)/g)].map((m) => [m[1]!, [m[2]!, m[3]!] as const]),
)

const luminance = (hex: string) => {
  const [r, g, b] = [1, 3, 5].map((i) => {
    const c = parseInt(hex.slice(i, i + 2), 16) / 255
    return c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4
  }) as [number, number, number]
  return 0.2126 * r + 0.7152 * g + 0.0722 * b
}
const contrast = (a: string, b: string) => {
  const [hi, lo] = [luminance(a), luminance(b)].sort((x, y) => y - x) as [number, number]
  return (hi + 0.05) / (lo + 0.05)
}

const text: [string, string[]][] = [
  // The update notice: ink text, an accent icon and buttons on accent-wash.
  ['ink', ['paper', 'surface', 'sunken', 'accent-wash', 'danger-wash', 'warn-wash']],
  ['soft', ['paper', 'surface', 'sunken', 'accent-wash', 'danger-wash', 'warn-wash']],
  ['faint', ['paper', 'surface', 'sunken']],
  ['accent', ['paper', 'surface', 'accent-wash']],
  ['on-accent', ['accent', 'accent-strong']],
  ['danger', ['paper', 'surface', 'sunken', 'danger-wash']],
  ['on-danger', ['danger', 'danger-strong']],
  // The checklist shows warnings in the side panel (on paper) as well as in dialogs.
  ['warn', ['paper', 'surface', 'sunken', 'warn-wash']],
  ['ok', ['surface', 'ok-wash']],
]

describe.each([
  ['light', 0],
  ['dark', 1],
] as const)('%s theme meets WCAG AA', (_, side) => {
  it.each(text.flatMap(([fg, bgs]) => bgs.map((bg) => [fg, bg] as const)))('%s text on %s', (fg, bg) => {
    expect(contrast(tokens[fg]![side], tokens[bg]![side])).toBeGreaterThanOrEqual(4.5)
  })
  it.each(['paper', 'surface', 'sunken'])('control borders on %s', (bg) => {
    expect(contrast(tokens.edge![side], tokens[bg]![side])).toBeGreaterThanOrEqual(3)
  })
})

it.each(PROFILE_COLORS)('white text on $name', ({ value }) => {
  expect(contrast('#ffffff', value)).toBeGreaterThanOrEqual(4.5)
})
