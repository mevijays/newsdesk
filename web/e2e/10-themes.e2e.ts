// Light and dark themes: one smoke pass each over the main screens.
import { SITES } from './support/env.ts'
import { expect, test, useDesk } from './support/fixtures.ts'
import { editorBox, newStory } from './support/story.ts'

const SCREENS = ['dashboard', 'stories', 'review', 'media', 'outbox', 'health', 'settings']

/** Relative luminance of a CSS rgb() colour, 0 for black and 1 for white. */
function luminance(rgb: string): number {
  const [r, g, b] = (rgb.match(/[\d.]+/g) ?? ['0', '0', '0']).slice(0, 3).map((v) => {
    const c = Number(v) / 255
    return c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4
  })
  return 0.2126 * r! + 0.7152 * g! + 0.0722 * b!
}

test.describe('themes', () => {
  const desk = useDesk([[SITES.wp72, 'editor']])

  for (const theme of ['Dark', 'Light'] as const) {
    test(`${theme.toLowerCase()} theme on every main screen`, async () => {
      const { page } = desk
      const profile = desk.profiles[0]!
      const errors: string[] = []
      page.on('pageerror', (e) => errors.push(e.message))
      await page.goto(`/p/${profile.id}/settings`)
      await page.getByRole('radio', { name: theme, exact: true }).check()
      await expect(page.locator('html')).toHaveAttribute('data-theme', theme.toLowerCase())

      const dark = theme === 'Dark'
      for (const screen of SCREENS) {
        await page.goto(`/p/${profile.id}/${screen}`)
        await expect(page.getByRole('main').getByRole('heading', { level: 1 })).toBeVisible()
        await expect(page.locator('html')).toHaveAttribute('data-theme', theme.toLowerCase())
        const [bg, ink] = await page.getByRole('main').evaluate((m) => {
          let el: Element | null = m
          let bg = 'rgba(0, 0, 0, 0)'
          while (el && /rgba\(0, 0, 0, 0\)|transparent/.test(bg)) {
            bg = getComputedStyle(el).backgroundColor
            el = el.parentElement
          }
          return [bg, getComputedStyle(m.querySelector('h1')!).color]
        })
        expect(luminance(bg!) < 0.2, `${screen} background ${bg}`).toBe(dark)
        // Text must stand out from the page: contrast ratio of at least 4.5.
        const [hi, lo] = [luminance(bg!), luminance(ink!)].sort((a, b) => b - a)
        expect((hi! + 0.05) / (lo! + 0.05), `${screen} heading contrast`).toBeGreaterThanOrEqual(4.5)
      }
      await newStory(desk, profile)
      await expect(editorBox(page)).toBeVisible()
      expect(errors).toEqual([])
    })
  }
})
