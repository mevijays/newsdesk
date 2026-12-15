// Opening an existing story and leaving it without changes must change nothing on the site.
// Seeded posts are only read with wp-cli here, never written.
import { BOTH } from './support/env.ts'
import { expect, test, useDesk } from './support/fixtures.ts'
import { editorBox, getStory, headlineBox, waitStory } from './support/story.ts'
import { postField, postsTitled } from './support/wp.ts'

// Posts the seed made for round-trip checks: plugin blocks, a table, columns, an embed, classic
// text, and a long Hindi story.
const SEEDED = ['Round trip: plugin', 'Round trip: table', 'Round trip: columns', 'Round trip: embed', 'Round trip: classic', 'Round trip: pullquote']

for (const site of BOTH) {
  test.describe(`existing stories on WordPress ${site.version}`, () => {
    const desk = useDesk([[site, 'editor']])

    for (const title of SEEDED) {
      test(`open and close "${title}" without changes`, async () => {
        const { page } = desk
        const profile = desk.profiles[0]!
        const [post] = (await postsTitled(site, title)).filter((p) => p.post_status !== 'trash')
        expect(post, `seeded post ${title}`).toBeTruthy()
        const before = { content: await postField(site, post!.ID, 'post_content'), modified: post!.post_modified }

        await page.goto(`/p/${profile.id}/stories`)
        await page.getByRole('searchbox', { name: 'Search stories' }).fill(title)
        await page.getByRole('main').getByRole('link', { name: title, exact: true }).click()
        await expect(headlineBox(page)).toHaveValue(title)
        await expect(editorBox(page)).toBeVisible()
        const id = new URL(page.url()).pathname.split('/').at(-1)!
        // Click into the text and move around, as a reader would; no typing.
        await editorBox(page).click()
        await page.keyboard.press('ArrowDown')
        await page.keyboard.press('ArrowUp')
        await page.waitForTimeout(2500) // longer than the autosave delay
        await page.getByRole('link', { name: 'Stories', exact: true }).first().click()
        await expect(page.getByRole('heading', { name: 'Stories', level: 1 })).toBeVisible()

        const local = await getStory(desk, id)
        expect(local.syncState).toBe('synced')
        // A sync afterwards sends nothing.
        await desk.api.syncNow(profile.id)
        await waitStory(desk, id, (s) => s.syncState === 'synced', 'still synced')
        expect((await desk.api.outbox(profile.id)).items).toHaveLength(0)
        expect(await postField(site, post!.ID, 'post_content')).toBe(before.content)
        expect(await postField(site, post!.ID, 'post_modified')).toBe(before.modified)
      })
    }
  })
}
