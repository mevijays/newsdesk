// A whole writing session with the network gone: new stories with pictures, a new tag, publish,
// schedule and a draft; then the network comes back and everything reaches the site once.
import { BOTH } from './support/env.ts'
import { expect, tag, test, uniqueTitle, useDesk } from './support/fixtures.ts'
import {
  chooseMove,
  details,
  editorBox,
  headlineBox,
  newStory,
  photo,
  publishNow,
  toasts,
  typeAtEnd,
  uploadThroughLibrary,
  waitOnSite,
  waitStory,
} from './support/story.ts'
import { postField, postsTitled, postTerms } from './support/wp.ts'

for (const site of BOTH) {
  test.describe(`offline session on WordPress ${site.version}`, () => {
    const desk = useDesk([[site, 'editor']])

    test('write offline, then sync', async () => {
      test.setTimeout(600_000)
      const { page, app } = desk
      const profile = desk.profiles[0]!
      const made: { id: string; title: string }[] = []
      const newTag = `${tag} बाढ़`
      app.offline = true
      try {
        await page.goto(`/p/${profile.id}/dashboard`)
        await page.getByRole('button', { name: 'Sync now' }).click()
        await expect(page.getByRole('status').filter({ hasText: /Site not answering|Offline/ })).toBeVisible({ timeout: 60_000 })

        // 1. A Hindi story with a new picture and a new tag, published.
        let id = await newStory(desk, profile)
        let title = uniqueTitle('नदी का जलस्तर बढ़ा, गाँव खाली कराए गए')
        await headlineBox(page).fill(title)
        await editorBox(page).click()
        await page.keyboard.type('प्रशासन ने तीन गाँव खाली कराए हैं।')
        await page.getByRole('toolbar', { name: 'Formatting' }).getByRole('button', { name: 'Image' }).click()
        const picker = page.getByRole('dialog', { name: 'Choose an image' })
        const file = `${tag}-${site.key}-river.jpg`
        await uploadThroughLibrary(page, picker, [photo(file)])
        await picker.getByRole('button', { name: new RegExp(`${file}$`) }).first().click()
        await details(page).getByRole('checkbox', { name: 'राजनीति' }).check()
        await details(page).getByRole('combobox', { name: 'Add a tag' }).fill(newTag)
        await details(page).getByRole('combobox', { name: 'Add a tag' }).press('Enter')
        await waitStory(desk, id, (s) => s.tags.includes(newTag) && (s.content ?? '').includes('wp:image'), 'saved')
        await publishNow(page)
        await expect(toasts(page)).toContainText('Waiting to be sent')
        made.push({ id, title })

        // 2. A Hinglish story scheduled for tomorrow.
        id = await newStory(desk, profile)
        title = uniqueTitle('Kal subah barish ka alert')
        await headlineBox(page).fill(title)
        await editorBox(page).click()
        await page.keyboard.type('Mausam vibhag ne kal ke liye alert jaari kiya hai.')
        await waitStory(desk, id, (s) => (s.content ?? '').includes('alert jaari'), 'saved')
        await chooseMove(page, /^Schedule/)
        const dialog = page.getByRole('dialog', { name: 'Schedule this story' })
        await dialog.getByRole('button', { name: 'Tomorrow 9:00' }).click()
        await dialog.getByRole('button', { name: 'Schedule', exact: true }).click()
        await expect(dialog).toBeHidden()
        made.push({ id, title })

        // 3. An English draft, saved on the site, then changed again before the network returns.
        id = await newStory(desk, profile)
        title = uniqueTitle('Relief camps open')
        await headlineBox(page).fill(title)
        await editorBox(page).click()
        await page.keyboard.type('Four relief camps opened.')
        await waitStory(desk, id, (s) => (s.content ?? '').includes('Four relief camps opened.'), 'saved')
        await chooseMove(page, 'Save as draft on the site')
        await typeAtEnd(page, ' More camps are planned.')
        await waitStory(desk, id, (s) => (s.content ?? '').includes('More camps are planned.'), 'saved')
        made.push({ id, title })

        await page.goto(`/p/${profile.id}/outbox`)
        for (const m of made) await expect(page.getByRole('main').getByText(m.title)).toBeVisible()
        for (const m of made) expect(await postsTitled(site, m.title)).toHaveLength(0)
      } finally {
        app.offline = false
      }

      await page.getByRole('button', { name: 'Sync now' }).click()
      await waitOnSite(desk, made[0]!.id, 300_000)
      await waitOnSite(desk, made[1]!.id, 300_000)
      await waitStory(desk, made[2]!.id, (s) => s.wpId > 0 && s.remoteStatus === 'draft', 'draft on the site', 300_000)
      await expect(page.getByRole('status').filter({ hasText: 'Online' })).toBeVisible({ timeout: 60_000 })

      const [hindi, hinglish, draft] = await Promise.all(made.map(async (m) => (await postsTitled(site, m.title))))
      for (const found of [hindi, hinglish, draft]) expect(found).toHaveLength(1)
      expect(hindi![0]!.post_status).toBe('publish')
      expect(await postTerms(site, hindi![0]!.ID, 'post_tag')).toEqual([newTag])
      expect(await postField(site, hindi![0]!.ID, 'post_content')).toMatch(/<img src="http:\/\/localhost:\d+\/wp-content\/uploads\//)
      expect(hinglish![0]!.post_status).toBe('future')
      expect(hinglish![0]!.post_date).toMatch(/ 09:00:00$/)
      expect(draft![0]!.post_status).toBe('draft')
      // The draft went out as it was when "Save as draft" was pressed; the later typing waits for the next send.
      expect(await postField(site, draft![0]!.ID, 'post_content')).toContain('Four relief camps opened.')
      expect(await postField(site, draft![0]!.ID, 'post_content')).not.toContain('More camps are planned.')
      expect((await waitStory(desk, made[2]!.id, (s) => s.wpId > 0, 'draft known')).syncState).not.toBe('synced')
    })
  })
}
