// Writing: stories in English, Hindi and Hinglish with every kind of block, the side panel fields,
// find and replace, focus mode, word count and version history. Each story is published and the
// site's copy is read back with wp-cli.
import type { Page } from '@playwright/test'
import { BOTH } from './support/env.ts'
import { expect, tag, test, uniqueTitle, useDesk } from './support/fixtures.ts'
import {
  backInText,
  blockType,
  details,
  DOC_END,
  editorBox,
  getStory,
  headlineBox,
  insert,
  moreMenu,
  newStory,
  openSection,
  photo,
  publishNow,
  toasts,
  typeAtEnd,
  uploadThroughLibrary,
  waitOnSite,
  waitStory,
} from './support/story.ts'
import { postField, postMeta, postTerms } from './support/wp.ts'

/** The summary field: by its label once it has one, by its place in the Summary section until then. */
const summaryBox = (page: Page) =>
  details(page)
    .getByRole('textbox', { name: 'Summary' })
    .or(details(page).locator('details', { has: page.locator('summary', { hasText: 'Summary' }) }).locator('textarea'))

const YOUTUBE = 'https://www.youtube.com/watch?v=jNQXAC9IVRw'

/** Waits until the local copy has the text, so the next step works on saved work. */
const saved = (desk: Parameters<typeof waitStory>[0], id: string, text: string) =>
  waitStory(desk, id, (s) => (s.content ?? '').includes(text), `saved with "${text}"`)

async function selectBackwards(page: Page, chars: number) {
  for (let i = 0; i < chars; i++) await page.keyboard.press('Shift+ArrowLeft')
}

for (const site of BOTH) {
  test.describe(`writing on WordPress ${site.version}`, () => {
    const desk = useDesk([[site, 'editor']])

    test('an English story with every kind of block and the story details', async () => {
      const { page } = desk
      const profile = desk.profiles[0]!
      const id = await newStory(desk, profile)
      const title = uniqueTitle('Council approves new bridge')
      await headlineBox(page).fill(title)

      // Paragraph with a link.
      await editorBox(page).click()
      await page.keyboard.type('The city council approved the bridge on Monday. Read the report')
      await selectBackwards(page, 'the report'.length)
      await page.getByRole('toolbar', { name: 'Formatting' }).getByRole('button', { name: 'Link' }).click()
      await page.getByLabel('Link address').fill('https://example.org/report')
      await page.getByRole('button', { name: 'Add', exact: true }).click()
      await backInText(page)
      await expect(editorBox(page).getByRole('link', { name: 'the report' })).toBeVisible()
      await page.keyboard.press('ArrowRight') // ends the selection after the link
      await page.keyboard.type('.')
      await page.keyboard.press('Enter')

      // Heading, list, quote.
      await blockType(page, 'Heading 2')
      await page.keyboard.type('What happens next')
      await page.keyboard.press('Enter')
      await blockType(page, 'Bulleted list')
      await page.keyboard.type('Work starts in March')
      await page.keyboard.press(DOC_END)
      // Enter in a list does not start a new item (reported bug), so the list has one item and the
      // next block starts from a fresh paragraph made by clicking below the text.
      await insert(page, 'Separator')
      await backInText(page)
      await page.keyboard.type('The mayor said the bridge was overdue.')
      await blockType(page, 'Quote')
      await page.keyboard.press(DOC_END)

      // Table.
      await insert(page, 'Table')
      await page.keyboard.type('Year')
      await page.keyboard.press('Tab')
      await page.keyboard.type('Cost')
      await page.keyboard.press('Tab')
      await page.keyboard.type('2027')
      await page.keyboard.press('Tab')
      await page.keyboard.type('40 crore')
      await expect(page.getByRole('toolbar', { name: 'Table' })).toBeVisible()

      // Embed.
      await insert(page, 'Embed')
      const embed = page.getByRole('dialog', { name: 'Embed a video or post' })
      await embed.getByLabel('Address').fill(YOUTUBE)
      await embed.getByRole('button', { name: 'Embed' }).click()
      await expect(editorBox(page).getByText('YouTube embed')).toBeVisible()

      // Image, uploaded through the picker, with a caption and alt text.
      await page.getByRole('toolbar', { name: 'Formatting' }).getByRole('button', { name: 'Image' }).click()
      const picker = page.getByRole('dialog', { name: 'Choose an image' })
      await uploadThroughLibrary(page, picker, [photo(`${tag}-bridge.jpg`)])
      await picker.getByRole('button', { name: new RegExp(`^(No description )?${tag}-bridge\\.jpg$`) }).click()
      await expect(picker).toBeHidden()
      const figure = editorBox(page).getByRole('figure').filter({ has: page.locator('img') }).last()
      await expect(figure).toBeVisible()
      await figure.locator('figcaption').click()
      await page.keyboard.type('The old bridge at dawn')
      await figure.locator('img').click()
      const panel = page.getByRole('dialog', { name: 'Image settings' }).or(page.getByLabel('Image settings'))
      await panel.getByLabel(/Alt text/).fill('A steel bridge over a wide river')
      await editorBox(page).click()
      await typeAtEnd(page, '')

      // Details panel: category, a new Hindi tag, featured image, summary, web address.
      const side = details(page)
      await side.getByRole('checkbox', { name: 'Politics' }).check()
      const hindiTag = `${tag} पुल`
      await side.getByRole('combobox', { name: 'Add a tag' }).fill(hindiTag)
      await side.getByRole('combobox', { name: 'Add a tag' }).press('Enter')
      await expect(side.getByRole('button', { name: `Remove tag ${hindiTag}` })).toBeVisible()
      await side.getByRole('button', { name: 'Choose image' }).click()
      const one = page.getByRole('dialog', { name: 'Choose an image' })
      await one.getByRole('list').getByRole('button').first().click()
      await expect(one).toBeHidden()
      await expect(side.getByRole('button', { name: 'Change' })).toBeVisible()
      await openSection(side, 'Summary')
      // The summary box has no accessible name (reported); found by its place until that is fixed.
      await summaryBox(page).fill('The council approved a new bridge.')
      await openSection(side, 'Web address')
      const slug = `${tag}-bridge-approved`
      await side.getByRole('textbox', { name: 'Web address' }).fill(slug)
      await headlineBox(page).click()

      const local = await waitStory(desk, id, (s) => s.slug === slug && s.excerpt !== '' && s.tags.length === 1, 'details saved')
      expect(local.categories).toHaveLength(1)

      await publishNow(page)
      const sent = await waitOnSite(desk, id)
      expect(sent.remoteStatus).toBe('publish')

      // What the site has.
      const content = await postField(site, sent.wpId, 'post_content')
      expect(await postField(site, sent.wpId, 'post_title')).toBe(title)
      expect(content).toContain('<!-- wp:heading -->')
      expect(content).toContain('What happens next')
      expect(content).toContain('<!-- wp:list -->')
      expect(content).toContain('<!-- wp:quote -->')
      expect(content).toContain('<!-- wp:table -->')
      expect(content).toContain('40 crore')
      expect(content).toContain('href="https://example.org/report"')
      expect(content).toContain('<!-- wp:embed')
      expect(content).toContain(YOUTUBE)
      expect(content).toMatch(/<!-- wp:image \{"id":\d+/)
      expect(content).toContain('alt="A steel bridge over a wide river"')
      expect(content).toContain('The old bridge at dawn</figcaption>')
      expect(content).not.toMatch(/src="[^"]*\/api\/media\//) // the site's own image address, not the app's
      expect(await postField(site, sent.wpId, 'post_excerpt')).toBe('The council approved a new bridge.')
      expect(await postField(site, sent.wpId, 'post_name')).toBe(slug)
      expect(await postTerms(site, sent.wpId, 'category')).toEqual(['Politics'])
      expect(await postTerms(site, sent.wpId, 'post_tag')).toEqual([hindiTag])
      expect(Number(await postMeta(site, sent.wpId, '_thumbnail_id'))).toBeGreaterThan(0)
    })

    test('a Hindi story keeps its Devanagari text and gets a Latin web address suggestion', async () => {
      const { page } = desk
      const id = await newStory(desk, desk.profiles[0]!)
      const title = uniqueTitle('बारिश के बाद शहर में जलभराव')
      await headlineBox(page).fill(title)
      await editorBox(page).click()
      await page.keyboard.type('मंगलवार को हुई तेज़ बारिश के बाद कई इलाकों में पानी भर गया।')
      await page.keyboard.press('Enter')
      await blockType(page, 'Heading 2')
      await page.keyboard.type('प्रशासन की तैयारी')
      await page.keyboard.press('Enter')
      await page.keyboard.type('नगर निगम ने पंप लगाए हैं।')
      await details(page).getByLabel('Story language').selectOption('hi')
      await details(page).getByRole('checkbox', { name: 'राजनीति' }).check()
      await openSection(details(page), 'Web address')
      // The suggestion starts with the run tag, which is already in Latin letters.
      await details(page).getByRole('button', { name: 'Use it' }).click()
      const local = await saved(desk, id, 'नगर निगम ने पंप लगाए हैं।')
      expect(local.slug).toMatch(new RegExp(`^${tag}-[a-z0-9-]+$`))
      await expect(page.getByText(/\d+ words/)).toContainText(/1[5-9] words|2\d words/)

      await publishNow(page)
      const sent = await waitOnSite(desk, id)
      expect(await postField(site, sent.wpId, 'post_title')).toBe(title)
      const content = await postField(site, sent.wpId, 'post_content')
      expect(content).toContain('मंगलवार को हुई तेज़ बारिश के बाद कई इलाकों में पानी भर गया।')
      expect(content).toContain('प्रशासन की तैयारी')
      expect(await postField(site, sent.wpId, 'post_name')).toBe(local.slug)
      expect(await postTerms(site, sent.wpId, 'category')).toEqual(['राजनीति'])
    })

    test('a Hinglish story is kept in Latin letters as written', async () => {
      const { page } = desk
      const id = await newStory(desk, desk.profiles[0]!)
      const title = uniqueTitle('Match mein last over ka thriller')
      await headlineBox(page).fill(title)
      await editorBox(page).click()
      const text = 'Aakhri over mein chhe run chahiye the aur Rohit ne do chhakke maar diye. Stadium mein sab khush the.'
      await page.keyboard.type(text)
      await details(page).getByLabel('Story language').selectOption('hinglish')
      await details(page).getByRole('checkbox', { name: 'Sport' }).check()
      await saved(desk, id, 'Stadium mein sab khush the.')
      await expect(page.getByText(/\d+ words/)).toContainText('19 words')

      await publishNow(page)
      const sent = await waitOnSite(desk, id)
      expect(await postField(site, sent.wpId, 'post_content')).toContain(text)
      expect(await postTerms(site, sent.wpId, 'category')).toEqual(['Sport'])
    })

    test('find and replace, focus mode and word count', async () => {
      const { page } = desk
      const id = await newStory(desk, desk.profiles[0]!)
      await headlineBox(page).fill(uniqueTitle('Find and replace check'))
      await editorBox(page).click()
      await page.keyboard.type('The minster spoke. Later the minster left. Nobody asked the minster.')
      await expect(page.getByText('11 words', { exact: false })).toBeVisible()

      await page.getByRole('toolbar', { name: 'Formatting' }).getByRole('button', { name: 'Find and replace' }).click()
      const find = page.getByRole('search', { name: 'Find and replace' })
      await find.getByRole('textbox', { name: 'Find' }).fill('minster')
      await expect(find.getByText('1 of 3')).toBeVisible()
      await find.getByRole('textbox', { name: 'Replace with' }).fill('minister')
      await find.getByRole('button', { name: 'Replace', exact: true }).click()
      await expect(find.getByText('1 of 2')).toBeVisible()
      await find.getByRole('button', { name: 'Replace all' }).click()
      await expect(find.getByText('No matches')).toBeVisible()
      await find.getByRole('button', { name: 'Close find' }).click()
      await expect(find).toBeHidden()
      const local = await saved(desk, id, 'Nobody asked the minister.')
      expect(local.content).not.toContain('minster')

      await page.getByRole('button', { name: 'Focus mode' }).click()
      await expect(page.getByRole('button', { name: 'Leave focus mode' })).toHaveAttribute('aria-pressed', 'true')
      await expect(details(page)).toBeHidden()
      await expect(page.getByRole('navigation', { name: 'Main' })).toBeHidden()
      await typeAtEnd(page, ' Typing still works in focus mode.')
      await saved(desk, id, 'Typing still works in focus mode.')
      await page.getByRole('button', { name: 'Leave focus mode' }).click()
      await expect(details(page)).toBeVisible()
    })

    test('version history: save a version, change the text, put the old one back', async () => {
      const { page } = desk
      const id = await newStory(desk, desk.profiles[0]!)
      await headlineBox(page).fill(uniqueTitle('History check'))
      await editorBox(page).click()
      await page.keyboard.type('The first version of this story.')
      await saved(desk, id, 'The first version of this story.')
      await moreMenu(page, 'Save a version')
      // The menu gives no message (Ctrl+S does), so look at the history itself.
      await expect
        .poll(async () => ((await desk.api.call<{ items: { reason: string }[] | null }>('GET', `/api/posts/${id}/versions`)).items ?? []).map((v) => v.reason))
        .toContain('manual')

      await editorBox(page).click()
      await page.keyboard.press('ControlOrMeta+a')
      await page.keyboard.type('A completely different second version.')
      await saved(desk, id, 'A completely different second version.')
      await page.keyboard.press('ControlOrMeta+s')
      await expect(toasts(page)).toContainText('This version is kept in the history.')

      await moreMenu(page, 'History')
      const history = page.getByRole('dialog', { name: 'History' })
      await history.getByRole('button', { name: /Saved by you/ }).last().click() // newest first
      await expect(history.getByText('The first version of this story.')).toBeVisible()
      await history.getByRole('button', { name: 'Use this version' }).click()
      await expect(toasts(page)).toContainText('Older version back in place')
      await expect(editorBox(page)).toContainText('The first version of this story.')
      const local = await saved(desk, id, 'The first version of this story.')
      expect(local.content).not.toContain('second version')

      // The replaced text is kept in the history too.
      await moreMenu(page, 'History')
      await expect(history.getByRole('listitem')).not.toHaveCount(1)
      await history.getByRole('button', { name: 'Close' }).click()
      expect((await getStory(desk, id)).wpId).toBe(0) // never sent
    })

    test('the summary field has a label for screen readers', async () => {
      // Bug: SidePanel puts a bare <textarea> in Field, so the "Summary" label is not tied to it.
      const { page } = desk
      await newStory(desk, desk.profiles[0]!)
      await openSection(details(page), 'Summary')
      await expect(details(page).getByRole('textbox', { name: 'Summary' })).toBeVisible()
    })

    test('Enter in a bulleted list starts a new item', async () => {
      // Bug: Enter inside a list item does nothing (the list item has no Enter binding), so a
      // writer cannot make a list of more than one item by typing.
      const { page } = desk
      const id = await newStory(desk, desk.profiles[0]!)
      await headlineBox(page).fill(uniqueTitle('List check'))
      await editorBox(page).click()
      await blockType(page, 'Bulleted list')
      await page.keyboard.type('one')
      await page.keyboard.press('Enter')
      await page.keyboard.type('two')
      await expect(editorBox(page).getByRole('listitem')).toHaveCount(2)
      await saved(desk, id, '<li>two</li>')
    })
  })
}

