// Pre-publish checklist and story templates (package M, milestone 4). Nothing here is sent to the
// site: every dialog is closed with "Not yet" or Cancel, except one templated story that is
// published once all instructions are replaced.
import { SITES, BOTH } from './support/env.ts'
import { expect, tag, test, uniqueTitle, useDesk } from './support/fixtures.ts'
import { details, editorBox, headlineBox, newStory, photo, uploadThroughLibrary, waitOnSite, waitStory } from './support/story.ts'
import { postField } from './support/wp.ts'

for (const site of BOTH) {
  test.describe(`pre-publish checklist on WordPress ${site.version}`, () => {
    // 0: editor, 1: contributor
    const desk = useDesk([
      [site, 'editor'],
      [site, 'contributor'],
    ])

    test('the publish dialog lists what is missing and still lets you go ahead', async () => {
      test.setTimeout(300_000)
      const { page } = desk
      const id = await newStory(desk, desk.profiles[0]!)
      // Long on purpose: over the headline length the checklist suggests.
      await headlineBox(page).fill(uniqueTitle('A very long headline about the district council meeting that went on late into the night and decided many things'))
      await editorBox(page).click()
      await page.keyboard.type('Read the minutes')
      for (let i = 0; i < 'the minutes'.length; i++) await page.keyboard.press('Shift+ArrowLeft')
      await page.keyboard.press('ControlOrMeta+k')
      await page.getByLabel('Link address').fill(`${site.url}/${tag}-no-such-page/`)
      await page.getByLabel('Link address').press('Enter')
      await page.keyboard.press('ArrowRight')
      await page.keyboard.type('. ')
      // A picture without a description.
      await page.getByRole('toolbar', { name: 'Formatting' }).getByRole('button', { name: 'Image' }).click()
      const picker = page.getByRole('dialog', { name: 'Choose an image' })
      const file = `${tag}-${site.key}-noalt.jpg`
      await uploadThroughLibrary(page, picker, [photo(file)])
      await picker.getByRole('button', { name: new RegExp(`${file}$`) }).first().click()
      await waitStory(desk, id, (s) => (s.content ?? '').includes('wp:image') && (s.content ?? '').includes('no-such-page'), 'saved')

      await page.getByRole('main').getByRole('button', { name: 'Publish', exact: true }).click()
      const dialog = page.getByRole('dialog', { name: 'Publish this story?' })
      const list = dialog.getByRole('region', { name: 'Before you publish' }).or(dialog.locator('section', { has: page.getByRole('heading', { name: 'Before you publish' }) }))
      await expect(list).toContainText('You can still go ahead.')
      await expect(list).toContainText('There is no featured image.')
      await expect(list).toContainText('No category is chosen.')
      await expect(list).toContainText(/The headline is \d+ characters long\. Up to about \d+ fit well; longer ones/)
      await expect(list).toContainText('1 picture in the text has no description')
      // The link check asks the site; the page does not exist there.
      await expect(list).toContainText('A link does not work: the page is not there.', { timeout: 60_000 })
      await expect(dialog.getByRole('button', { name: 'Publish', exact: true })).toBeEnabled()

      // Fix takes the writer to the place: for the featured image, the image picker.
      await list.getByRole('button', { name: 'Fix: There is no featured image.' }).click()
      await expect(dialog).toBeHidden()
      const featured = page.getByRole('dialog', { name: 'Choose an image' })
      await expect(featured).toBeVisible()
      await featured.getByRole('button', { name: 'Close' }).click()
      // And for the category, the categories in the side panel.
      await page.getByRole('main').getByRole('button', { name: 'Publish', exact: true }).click()
      await dialog.getByRole('button', { name: /^Fix: No category is chosen/ }).click()
      await expect(dialog).toBeHidden()
      // Both sites have more than 8 categories, so the category search comes first.
      await expect(details(page).getByRole('searchbox', { name: 'Find a category' })).toBeFocused()
      expect((await waitStory(desk, id, () => true, 'read')).wpId).toBe(0) // nothing was sent
    })

    test('the side panel shows the same checklist while writing', async () => {
      const { page } = desk
      await expect(details(page)).toContainText('Ready to publish?')
      await expect(details(page)).toContainText('There is no featured image.')
      await details(page).getByRole('checkbox', { name: 'Politics' }).check()
      await expect(details(page)).not.toContainText('No category is chosen.')
    })

    test('schedule and submit-for-review dialogs show the checklist too', async () => {
      const { page } = desk
      await page.getByRole('main').getByRole('button', { name: 'More ways to publish' }).click()
      await page.getByRole('menuitem', { name: /^Schedule/ }).click()
      const schedule = page.getByRole('dialog', { name: 'Schedule this story' })
      await expect(schedule).toContainText('There is no featured image.')
      await schedule.getByRole('button', { name: 'Not yet' }).click()

      // As the contributor.
      const id = await newStory(desk, desk.profiles[1]!)
      await headlineBox(page).fill(uniqueTitle('Contributor checklist'))
      await editorBox(page).click()
      await page.keyboard.type('Short text.')
      await waitStory(desk, id, (s) => (s.content ?? '').includes('Short text.'), 'saved')
      await page.getByRole('main').getByRole('button', { name: 'Submit for review' }).click()
      const submit = page.getByRole('dialog', { name: /Submit this story for review/ })
      await expect(submit).toContainText('No category is chosen.')
      await submit.getByRole('button', { name: 'Not yet' }).click()
      await expect(submit).toBeHidden()
    })
  })
}

test.describe('story templates', () => {
  const site = SITES.wp72
  const desk = useDesk([[site, 'editor']], { sync: false })

  const cases: [string, string, string][] = [
    ['Breaking news', 'English', 'What we know'],
    ['Breaking news', 'हिन्दी (Hindi)', 'अब तक क्या पता है'],
    ['Match report', 'English', ''],
    ['Obituary', 'हिन्दी (Hindi)', ''],
    ['Interview', 'English', ''],
  ]
  for (const [kind, language, heading] of cases) {
    test(`${kind} in ${language} starts with headings and instructions`, async () => {
      const { page } = desk
      const id = await newStory(desk, desk.profiles[0]!, kind, language)
      await expect(editorBox(page).getByRole('heading', { level: 2 }).first()).toBeVisible()
      if (heading) await expect(editorBox(page).getByRole('heading', { name: heading })).toBeVisible()
      const story = await waitStory(desk, id, (s) => (s.content ?? '').includes('[['), 'template text')
      expect(story.content).toContain('<!-- wp:heading -->')
      if (language.includes('Hindi')) expect(story.content).toMatch(/[ऀ-ॿ]/)
    })
  }

  test('leftover instructions are flagged; replaced ones are not, and the story publishes cleanly', async () => {
    test.setTimeout(300_000)
    const { page } = desk
    const id = await newStory(desk, desk.profiles[0]!, 'Breaking news', 'English')
    await headlineBox(page).fill(uniqueTitle('Fire at the grain market'))
    await page.getByRole('main').getByRole('button', { name: 'Publish', exact: true }).click()
    const dialog = page.getByRole('dialog', { name: 'Publish this story?' })
    await expect(dialog).toContainText(/\d+ instructions from the template are still in the story/)
    await dialog.getByRole('button', { name: 'Not yet' }).click()

    // A click on an instruction selects all of it, so typing replaces it.
    let n = 0
    for (; n < 20; n++) {
      const left = editorBox(page).getByTitle('Template instruction: replace it with your text').first()
      if (!(await left.count())) break
      await left.click()
      await page.keyboard.type(`Fact ${n + 1} from the fire brigade.`)
    }
    expect(n).toBeGreaterThan(1)
    const local = await waitStory(desk, id, (s) => !(s.content ?? '').includes('[['), 'instructions replaced')
    expect(local.content).toContain('Fact 1 from the fire brigade.')
    await details(page).getByRole('checkbox', { name: 'Business' }).check()
    await page.getByRole('main').getByRole('button', { name: 'Publish', exact: true }).click()
    await expect(dialog).toContainText('No template instructions are left.')
    await dialog.getByRole('button', { name: 'Publish', exact: true }).click()
    const sent = await waitOnSite(desk, id)
    const content = await postField(site, sent.wpId, 'post_content')
    expect(content).not.toContain('[[')
    expect(content).toContain('What we know')
  })
})
