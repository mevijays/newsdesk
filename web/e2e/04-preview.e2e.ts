// Preview: the story as readers would see it, offline, at computer, tablet and phone widths.
import { BOTH } from './support/env.ts'
import { expect, test, uniqueTitle, useDesk } from './support/fixtures.ts'
import { blockType, editorBox, headlineBox, newStory, waitStory } from './support/story.ts'

for (const site of BOTH) {
  test.describe(`preview on WordPress ${site.version}`, () => {
    const desk = useDesk([[site, 'editor']])

    test('offline preview at three widths', async () => {
      const { page, app } = desk
      app.offline = true
      try {
        const id = await newStory(desk, desk.profiles[0]!)
        const title = uniqueTitle('चुनाव से पहले रैली')
        await headlineBox(page).fill(title)
        await editorBox(page).click()
        await page.keyboard.type('Pehla paragraph of the preview story.')
        await page.keyboard.press('Enter')
        await blockType(page, 'Heading 2')
        await page.keyboard.type('Second part')
        await waitStory(desk, id, (s) => (s.content ?? '').includes('Second part'), 'saved')

        await page.getByRole('button', { name: 'Preview' }).click()
        const dialog = page.getByRole('dialog', { name: 'Preview' })
        const frame = dialog.locator('iframe[title="Story preview"]')
        const story = dialog.frameLocator('iframe[title="Story preview"]')
        await expect(story.getByRole('heading', { level: 1 })).toHaveText(title)
        await expect(story.getByRole('heading', { level: 2, name: 'Second part' })).toBeVisible()
        await expect(story.getByText('Pehla paragraph of the preview story.')).toBeVisible()
        // Never sent, so there is no "on the site" link.
        await expect(dialog.getByRole('link', { name: /Open on the site/ })).toHaveCount(0)

        const widths: [string, number][] = [
          ['Computer', 1100],
          ['Tablet', 768],
          ['Phone', 375],
        ]
        for (const [label, px] of widths) {
          await dialog.getByRole('radio', { name: label }).check()
          await expect.poll(async () => Math.round((await frame.boundingBox())?.width ?? 0)).toBe(px)
          await expect(story.getByRole('heading', { level: 1 })).toHaveText(title)
        }
        await dialog.getByRole('button', { name: 'Close preview' }).click()
        await expect(dialog).toBeHidden()
      } finally {
        app.offline = false
      }
    })
  })
}
