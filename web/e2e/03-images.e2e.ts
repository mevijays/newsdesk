// Images: upload to the library, describe, crop and shrink, use offline in a story, and send on publish.
import { BOTH } from './support/env.ts'
import { expect, tag, test, uniqueTitle, useDesk } from './support/fixtures.ts'
import {
  details,
  editorBox,
  headlineBox,
  mediaList,
  newStory,
  photo,
  publishNow,
  toasts,
  uploadThroughLibrary,
  waitOnSite,
  waitStory,
  type MediaItem,
} from './support/story.ts'
import { itemsTagged, postField, postMeta, wpJSON } from './support/wp.ts'

for (const site of BOTH) {
  test.describe(`images on WordPress ${site.version}`, () => {
    const desk = useDesk([[site, 'editor']])
    const name = `${tag}-${site.key}-market.jpg`
    let cropped: MediaItem

    test('upload to the library and describe the picture', async () => {
      const { page } = desk
      const profile = desk.profiles[0]!
      await page.goto(`/p/${profile.id}/media`)
      const here = page.getByRole('tabpanel', { name: 'On this computer' })
      await uploadThroughLibrary(page, here, [photo(name)])
      await here.getByRole('button', { name: new RegExp(`${name}$`) }).first().click()
      const detail = page.getByRole('dialog', { name })
      await expect(detail.getByText('1600 × 1000 pixels')).toBeVisible()
      await expect(detail.getByText('Only on this computer')).toBeVisible()
      await detail.getByLabel('Description for people who cannot see it').fill('Vegetable stalls at the morning market')
      await detail.getByLabel('Caption').fill('The market opens at six')
      await detail.getByLabel('Credit').fill('Staff photographer')
      await detail.getByLabel('Credit').blur()
      await expect.poll(async () => (await mediaList(desk, profile.id, tag)).find((m) => m.fileName === name)?.caption).toBe('The market opens at six')
    })

    test('crop to 16:9 and shrink; the original stays', async () => {
      const { page } = desk
      const profile = desk.profiles[0]!
      const detail = page.getByRole('dialog', { name })
      await detail.getByRole('button', { name: 'Crop, turn or shrink' }).click()
      const crop = page.getByRole('dialog', { name: 'Crop, turn or shrink' })
      await crop.getByRole('radio', { name: '16:9' }).check()
      await crop.getByLabel('Size', { exact: true }).selectOption({ label: 'At most 800 pixels wide or high' })
      await expect(crop.getByText('The new image will be 800 × 450 pixels.')).toBeVisible()
      // The crop box moves with the keyboard as well as with the mouse.
      await crop.getByRole('slider', { name: /Crop area/ }).press('ArrowUp')
      await crop.getByRole('button', { name: 'Save as new image' }).click()
      await expect(toasts(page)).toContainText('New image made')
      await expect(page.getByRole('dialog').getByText('800 × 450 pixels')).toBeVisible()
      await page.getByRole('dialog').getByRole('button', { name: 'Close' }).click()

      const mine = (await mediaList(desk, profile.id, tag)).filter((m) => m.fileName === name)
      expect(mine.map((m) => `${m.width}x${m.height}`).sort()).toEqual(['1600x1000', '800x450'])
      cropped = mine.find((m) => m.width === 800)!
      expect(cropped.altText).toBe('Vegetable stalls at the morning market') // the description goes with the copy
    })

    test('used offline in a story, then sent once with the story', async () => {
      const { page, app } = desk
      const profile = desk.profiles[0]!
      app.offline = true
      let id: string
      try {
        id = await newStory(desk, profile)
        await headlineBox(page).fill(uniqueTitle('Market prices fall'))
        await editorBox(page).click()
        await page.keyboard.type('Vegetable prices fell this week.')
        await page.getByRole('toolbar', { name: 'Formatting' }).getByRole('button', { name: 'Image' }).click()
        const picker = page.getByRole('dialog', { name: 'Choose an image' })
        await picker.getByRole('button', { name: 'Vegetable stalls at the morning market' }).first().click()
        // The picture shows from this computer although the site is unreachable.
        const img = editorBox(page).getByRole('img', { name: 'Vegetable stalls at the morning market' })
        await expect(img).toBeVisible()
        await expect.poll(() => img.evaluate((e: HTMLImageElement) => e.naturalWidth)).toBeGreaterThan(0)
        await details(page).getByRole('button', { name: 'Choose image' }).click()
        await page.getByRole('dialog', { name: 'Choose an image' }).getByRole('button', { name: 'Vegetable stalls at the morning market' }).first().click()
        await details(page).getByRole('checkbox', { name: 'Business' }).check()
        await waitStory(desk, id, (s) => !!s.featuredMediaId && (s.content ?? '').includes('wp:image'), 'image saved')
        await publishNow(page)
        await expect(toasts(page)).toContainText('Waiting to be sent')
        await page.getByRole('link', { name: 'Outbox' }).click()
        await expect(page.getByRole('main')).toContainText('Market prices fall')
      } finally {
        app.offline = false
      }
      await desk.api.call('POST', `/api/profiles/${profile.id}/sync`)
      const sent = await waitOnSite(desk, id!, 240_000)

      const content = await postField(site, sent.wpId, 'post_content')
      const att = Number(/<!-- wp:image \{"id":(\d+)/.exec(content)?.[1])
      expect(att).toBeGreaterThan(0)
      expect(Number(await postMeta(site, sent.wpId, '_thumbnail_id'))).toBe(att) // one upload serves both
      const meta = await wpJSON<{ width: number; height: number }>(site, 'post', 'meta', 'get', String(att), '_wp_attachment_metadata')
      expect([meta.width, meta.height]).toEqual([800, 450])
      expect(await postField(site, att, 'post_excerpt')).toBe('The market opens at six') // WordPress keeps the caption there
      expect(await postMeta(site, att, '_wp_attachment_image_alt')).toBe('Vegetable stalls at the morning market')
      const uploads = (await itemsTagged(site, tag, 'attachment')).filter((a) => a.post_title.startsWith(`${tag}-${site.key}-market`))
      expect(uploads).toHaveLength(1) // only the image the story uses, and only once
      expect((await mediaList(desk, profile.id, tag)).find((m) => m.id === cropped.id)?.uploadState).toBe('uploaded')
    })
  })
}
