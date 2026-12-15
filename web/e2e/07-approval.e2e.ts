// Approval on WordPress 7.2 with the NewsDesk plugin: a contributor submits, the desk chief returns
// it with a note, the contributor sees the note and submits again, the chief approves and
// publishes, and the contributor sees that it was published.
import type { Profile } from './support/app.ts'
import { SITES } from './support/env.ts'
import { expect, test, uniqueTitle, useDesk } from './support/fixtures.ts'
import { editorBox, headlineBox, newStory, toasts, typeAtEnd, waitOnSite, waitStory } from './support/story.ts'
import { postsTitled } from './support/wp.ts'

const site = SITES.wp72

test.describe('approval on WordPress 7.2', () => {
  // 0: contributor, 1: chief (custom role desk_chief, which may publish others' stories)
  const desk = useDesk([
    [site, 'contributor'],
    [site, 'chief'],
  ])
  const title = uniqueTitle('Ward councillor opens new library')
  let writerStory = ''

  const writer = () => desk.profiles[0]!
  const chief = () => desk.profiles[1]!

  /** The chief opens the story from the review queue. */
  async function openFromQueue(profile: Profile) {
    const { page } = desk
    await desk.api.syncNow(profile.id)
    await page.goto(`/p/${profile.id}/review`)
    await expect(page.getByRole('heading', { name: 'Review queue', level: 1 })).toBeVisible()
    await page.getByRole('main').getByRole('link', { name: new RegExp(title) }).click()
    await expect(page.getByRole('heading', { name: 'Waiting for your review' })).toBeVisible()
  }

  test('the contributor submits a story', async () => {
    const { page } = desk
    writerStory = await newStory(desk, writer())
    await headlineBox(page).fill(title)
    await editorBox(page).click()
    await page.keyboard.type('The new library on Station Road opened on Saturday with 4,000 books.')
    await waitStory(desk, writerStory, (s) => (s.content ?? '').includes('4,000 books'), 'saved')
    await page.getByRole('main').getByRole('button', { name: 'Submit for review' }).click()
    await page.getByRole('dialog', { name: /Submit this story for review/ }).getByRole('button', { name: 'Submit for review' }).click()
    const sent = await waitOnSite(desk, writerStory)
    expect(sent.remoteStatus).toBe('pending')
    await expect(page.getByRole('region', { name: 'Review' })).toContainText('In review')
  })

  test('the chief returns it with a note', async () => {
    const { page } = desk
    await openFromQueue(chief())
    await page.getByRole('button', { name: 'Return with note…' }).click()
    const dialog = page.getByRole('dialog', { name: 'Return to the writer' })
    await expect(dialog.getByRole('button', { name: 'Return with note' })).toBeDisabled()
    await dialog.getByLabel('What should change?').fill('Add the opening hours, please.')
    await dialog.getByRole('button', { name: 'Return with note' }).click()
    await expect(toasts(page)).toContainText('Returned to')
    await expect.poll(async () => (await postsTitled(site, title))[0]?.post_status, { timeout: 120_000 }).toBe('draft')
  })

  test('the contributor sees the note and submits again', async () => {
    const { page } = desk
    await desk.api.syncNow(writer().id)
    const review = page.getByRole('region', { name: 'Review' })
    // Notes are fetched from the site at most every 30 seconds when a story opens (and every 5
    // minutes otherwise), so the writer may need to open the story again.
    await expect(async () => {
      await page.goto(`/p/${writer().id}/stories/${writerStory}`)
      await expect(review).toContainText('Returned by', { timeout: 5_000 })
    }).toPass({ timeout: 180_000, intervals: [10_000] })
    await expect(review).toContainText('Add the opening hours, please.')
    await typeAtEnd(page, ' It is open from 9 am to 7 pm, Tuesday to Sunday.')
    await waitStory(desk, writerStory, (s) => (s.content ?? '').includes('9 am to 7 pm'), 'saved')
    await review.getByRole('button', { name: 'Submit again for review' }).click()
    await waitStory(desk, writerStory, (s) => s.remoteStatus === 'pending' && s.syncState === 'synced', 'submitted again', 180_000)
    expect((await postsTitled(site, title))[0]?.post_status).toBe('pending')
  })

  test('the chief approves and publishes', async () => {
    const { page } = desk
    await openFromQueue(chief())
    await expect(editorBox(page)).toContainText('9 am to 7 pm') // the resubmitted text
    await page.getByRole('button', { name: 'Approve and publish' }).first().click()
    const dialog = page.getByRole('dialog', { name: 'Approve and publish?' })
    await dialog.getByLabel('Note for the writer (optional)').fill('Thanks, published.')
    await dialog.getByRole('button', { name: 'Approve and publish' }).click()
    await expect(toasts(page)).toContainText('Approved')
    await expect.poll(async () => (await postsTitled(site, title))[0]?.post_status, { timeout: 120_000 }).toBe('publish')
    const all = await postsTitled(site, title)
    expect(all).toHaveLength(1)
  })

  test('the contributor sees that it was published', async () => {
    const { page } = desk
    await desk.api.syncNow(writer().id)
    await waitStory(desk, writerStory, (s) => s.remoteStatus === 'publish', 'published seen by the writer', 120_000)
    await page.goto(`/p/${writer().id}/stories/${writerStory}`)
    await expect(page.getByRole('complementary', { name: 'Story details' })).toContainText('Published')
    await expect(async () => {
      await page.goto(`/p/${writer().id}/stories/${writerStory}`)
      await expect(page.getByRole('region', { name: 'Review' })).toContainText('Approved by', { timeout: 5_000 })
    }).toPass({ timeout: 180_000, intervals: [10_000] })
    await expect(page.getByRole('region', { name: 'Review' })).toContainText('Thanks, published.')
    await page.goto(`/p/${writer().id}/stories?tab=publish`)
    await expect(page.getByRole('main').getByRole('link', { name: title })).toBeVisible()
  })
})
