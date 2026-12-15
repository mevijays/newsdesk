// Publishing: draft on the site, publish now, schedule on the site's clock, submit for review as a
// contributor, and the outbox while offline. Every story must reach the site exactly once.
import type { Page } from '@playwright/test'
import { BOTH } from './support/env.ts'
import { expect, test, uniqueTitle, useDesk, type Desk } from './support/fixtures.ts'
import { chooseMove, editorBox, headlineBox, newStory, publishNow, toasts, waitOnSite, waitStory } from './support/story.ts'
import { postsTitled, siteTimezone } from './support/wp.ts'

async function write(desk: Desk, profileIndex: number, words: string, body: string) {
  const id = await newStory(desk, desk.profiles[profileIndex]!)
  const title = uniqueTitle(words)
  await headlineBox(desk.page).fill(title)
  await editorBox(desk.page).click()
  await desk.page.keyboard.type(body)
  await waitStory(desk, id, (s) => (s.content ?? '').includes(body), 'saved')
  return { id, title }
}

/** The site's local wall clock for a moment, as WordPress stores post_date. */
function wallClock(at: Date, zone: string) {
  const parts = Object.fromEntries(
    new Intl.DateTimeFormat('en-GB', { timeZone: zone, year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', hourCycle: 'h23' })
      .formatToParts(at)
      .map((p) => [p.type, p.value]),
  )
  return { date: `${parts.year}-${parts.month}-${parts.day}`, time: `${parts.hour}:${parts.minute}` }
}

const onSiteOnce = async (site: Parameters<typeof postsTitled>[0], title: string) => {
  const found = await postsTitled(site, title)
  expect(found, `posts titled ${title}`).toHaveLength(1)
  return found[0]!
}

async function confirmDialog(page: Page, name: string | RegExp, button: string) {
  const dialog = page.getByRole('dialog', { name })
  await dialog.getByRole('button', { name: button, exact: true }).click()
  await expect(dialog).toBeHidden()
}

for (const site of BOTH) {
  test.describe(`publishing on WordPress ${site.version}`, () => {
    // 0: editor (may publish), 1: contributor (may only submit for review)
    const desk = useDesk([
      [site, 'editor'],
      [site, 'contributor'],
    ])

    test('save as a draft on the site', async () => {
      const { id, title } = await write(desk, 0, 'Draft for the desk', 'A draft that waits on the site.')
      await chooseMove(desk.page, 'Save as draft on the site')
      const sent = await waitOnSite(desk, id)
      expect(sent.remoteStatus).toBe('draft')
      expect((await onSiteOnce(site, title)).post_status).toBe('draft')
    })

    test('publish now', async () => {
      const { id, title } = await write(desk, 0, 'Published at once', 'This goes live straight away.')
      await publishNow(desk.page)
      await expect(toasts(desk.page)).toContainText(/Done|Waiting to be sent/)
      const sent = await waitOnSite(desk, id)
      expect(sent.remoteStatus).toBe('publish')
      expect((await onSiteOnce(site, title)).post_status).toBe('publish')
      await expect(desk.page.getByRole('link', { name: /See it on the site/ })).toBeVisible()
    })

    test('schedule on the site’s clock', async () => {
      const { page } = desk
      const zone = await siteTimezone(site)
      const { id, title } = await write(desk, 0, 'Scheduled for later', 'This story goes out in three days.')
      await chooseMove(page, /^Schedule/)
      const dialog = page.getByRole('dialog', { name: 'Schedule this story' })
      await expect(dialog.getByLabel(/Date and time on the site’s clock/)).toBeVisible()
      await expect(dialog).toContainText(zone)
      const at = wallClock(new Date(Date.now() + 3 * 24 * 3600_000), zone)
      await dialog.getByLabel(/Date and time on the site’s clock/).fill(`${at.date}T07:30`)
      // The browser runs in London, so the dialog also gives the time on this computer.
      await expect(dialog).toContainText('on this computer')
      await dialog.getByRole('button', { name: 'Schedule', exact: true }).click()
      await expect(dialog).toBeHidden()
      const sent = await waitOnSite(desk, id)
      expect(sent.remoteStatus).toBe('future')
      const post = await onSiteOnce(site, title)
      expect(post.post_status).toBe('future')
      expect(post.post_date).toBe(`${at.date} 07:30:00`)
      // Asia/Kolkata is UTC+5:30 all year.
      expect(new Date(`${post.post_date_gmt.replace(' ', 'T')}Z`).toISOString()).toBe(new Date(sent.scheduledAt!).toISOString())
      await expect(page.getByRole('complementary', { name: 'Story details' })).toContainText(`Site time, ${zone}`)
    })

    test('a contributor submits for review', async () => {
      const { page } = desk
      const { id, title } = await write(desk, 1, 'Contributor story', 'Written by a contributor for the desk.')
      await expect(page.getByRole('main').getByRole('button', { name: 'Publish', exact: true })).toHaveCount(0)
      await page.getByRole('main').getByRole('button', { name: 'Submit for review' }).click()
      await confirmDialog(page, /Submit this story for review/, 'Submit for review')
      const sent = await waitOnSite(desk, id)
      expect(sent.remoteStatus).toBe('pending')
      expect((await onSiteOnce(site, title)).post_status).toBe('pending')
    })

    test('the outbox holds stories while offline and sends them once when back online', async () => {
      const { page, app } = desk
      const profile = desk.profiles[0]!
      app.offline = true
      let first: { id: string; title: string }, second: { id: string; title: string }
      try {
        first = await write(desk, 0, 'Sent from the outbox', 'Written and published with no connection.')
        await publishNow(page)
        await expect(toasts(page)).toContainText('Waiting to be sent')
        second = await write(desk, 0, 'Second outbox story', 'A draft that also waits.')
        await chooseMove(page, 'Save as draft on the site')
        await page.goto(`/p/${profile.id}/outbox`)
        const main = page.getByRole('main')
        await expect(main.getByText(first.title)).toBeVisible()
        await expect(main.getByText(second.title)).toBeVisible()
        // Pressing send again while offline must not make a second copy later.
        const retry = main.getByRole('button', { name: /Send now|Try again|Retry/ }).first()
        if (await retry.isVisible()) await retry.click()
        expect((await desk.api.outbox(profile.id)).items.length).toBeGreaterThanOrEqual(2)
        expect(await postsTitled(site, first.title)).toHaveLength(0)
      } finally {
        app.offline = false
      }
      await desk.api.call('POST', `/api/profiles/${profile.id}/sync`)
      await waitOnSite(desk, first!.id, 240_000)
      await waitOnSite(desk, second!.id, 240_000)
      await expect(page.getByRole('heading', { name: 'Nothing is waiting' })).toBeVisible({ timeout: 60_000 })
      expect((await onSiteOnce(site, first!.title)).post_status).toBe('publish')
      expect((await onSiteOnce(site, second!.title)).post_status).toBe('draft')
    })
  })
}
