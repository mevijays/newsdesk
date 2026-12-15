import { readFileSync } from 'node:fs'
import path from 'node:path'
import type { Locator, Page } from '@playwright/test'
import type { Profile } from './app.ts'
import { sleep } from './app.ts'
import { webDir } from './env.ts'
import { expect, type Desk } from './fixtures.ts'

/** The fields of a story as the local API returns them; only those tests read. */
export interface Story {
  id: string
  wpId: number
  title: string
  content?: string
  excerpt: string
  slug: string
  status: string
  remoteStatus: string
  syncState: string
  syncIssue: { code: string; title: string } | null
  scheduledAt: string | null
  featuredMediaId: string
  categories: number[]
  tags: string[]
  link: string
  revision: number
}

export interface MediaItem {
  id: string
  wpId: number
  fileName: string
  altText: string
  caption: string
  width: number
  height: number
  uploadState: string
}

export const getStory = (desk: Desk, id: string) => desk.api.call<Story>('GET', `/api/posts/${id}`)

/** Polls the local copy until `ok` holds. */
export async function waitStory(desk: Desk, id: string, ok: (s: Story) => boolean, what: string, timeoutMs = 120_000): Promise<Story> {
  const deadline = Date.now() + timeoutMs
  let last: Story | undefined
  while (Date.now() < deadline) {
    last = await getStory(desk, id)
    if (ok(last)) return last
    await sleep(500)
  }
  throw new Error(`story ${id} never got to: ${what}; last state ${last?.status}/${last?.syncState} ${last?.syncIssue?.title ?? ''}`)
}

/** Waits until the site has this story at its current revision. */
export const waitOnSite = (desk: Desk, id: string, timeoutMs = 180_000) =>
  waitStory(desk, id, (s) => s.wpId > 0 && s.syncState === 'synced', 'sent to the site', timeoutMs)

export const editorBox = (page: Page): Locator => page.getByRole('textbox', { name: 'Story text' })
export const headlineBox = (page: Page): Locator => page.getByRole('textbox', { name: 'Headline' })
export const details = (page: Page): Locator => page.getByRole('complementary', { name: 'Story details' })
export const toasts = (page: Page): Locator => page.getByRole('region', { name: 'Messages' })

export const storyIdOf = (page: Page) => new URL(page.url()).pathname.split('/').at(-1)!

/**
 * Opens the story list and starts a new story; returns its local id. Package M added a dialog that
 * offers Blank or a template; without the dialog the story opens at once.
 */
export async function newStory(desk: Desk, profile: Profile, template = 'Blank', language?: string): Promise<string> {
  const { page } = desk
  await page.goto(`/p/${profile.id}/stories`)
  await page.getByRole('main').getByRole('button', { name: 'New story' }).first().click()
  const dialog = page.getByRole('dialog', { name: 'New story' })
  await expect(headlineBox(page).or(dialog)).toBeVisible()
  if (await dialog.isVisible()) {
    await dialog.getByRole('radio', { name: new RegExp(`^${template}\\b`) }).check()
    if (language) await dialog.getByRole('radio', { name: language, exact: true }).check()
    await dialog.getByRole('button', { name: 'Start writing' }).click()
  }
  await expect(headlineBox(page)).toBeVisible()
  return storyIdOf(page)
}

/** Picks a block type from the toolbar's block menu, for the paragraph the cursor is in. */
export async function blockType(page: Page, name: string) {
  await page.getByRole('toolbar', { name: 'Formatting' }).getByRole('button', { name: /^Block type/ }).click()
  await page.getByRole('menuitem', { name, exact: true }).click()
  // The menu gives focus back to the text a moment later.
  await expect(editorBox(page)).toBeFocused()
}

export async function insert(page: Page, name: string) {
  await page.getByRole('toolbar', { name: 'Formatting' }).getByRole('button', { name: 'Insert' }).click()
  await page.getByRole('menuitem', { name, exact: true }).click()
}

/** Waits until typing goes into the story again, after a menu or panel. */
export const backInText = (page: Page) => expect(editorBox(page)).toBeFocused()

/** The key for the end of the document: on macOS End only scrolls. */
export const DOC_END = process.platform === 'darwin' ? 'Meta+ArrowDown' : 'Control+End'
export const LINE_END = process.platform === 'darwin' ? 'Meta+ArrowRight' : 'End'

/** Types into the story at the end of the text. */
export async function typeAtEnd(page: Page, text: string) {
  const box = editorBox(page)
  await box.click()
  await page.keyboard.press(DOC_END)
  if (text) await page.keyboard.type(text)
}

export async function moreMenu(page: Page, item: string) {
  await page.getByRole('main').getByRole('button', { name: 'More', exact: true }).click()
  await page.getByRole('menuitem', { name: item }).click()
}

/** A small photo with a tagged file name, made fresh so its hash is new to the site. */
export function photo(name: string): { name: string; mimeType: string; buffer: Buffer } {
  const base = readFileSync(path.join(webDir, 'e2e', 'fixtures', 'photo.jpg'))
  // JPEG readers ignore bytes after the end marker; this makes every upload a different file.
  const buffer = Buffer.concat([base, Buffer.from(`\n${name}\n`)])
  return { name, mimeType: 'image/jpeg', buffer }
}

/** Adds photos through the library's own "Add images" button. */
export async function uploadThroughLibrary(page: Page, scope: Locator, files: ReturnType<typeof photo>[]) {
  const chooser = page.waitForEvent('filechooser')
  await scope.getByRole('button', { name: 'Add images' }).click()
  await (await chooser).setFiles(files)
  await expect(scope.getByText(`${files.length} of ${files.length} added`)).toBeVisible({ timeout: 60_000 })
}

export async function mediaList(desk: Desk, profileId: string, search = ''): Promise<MediaItem[]> {
  const q = search ? `?search=${encodeURIComponent(search)}` : ''
  return (await desk.api.call<{ items: MediaItem[] }>('GET', `/api/profiles/${profileId}/media${q}`)).items
}

/** The publish button and its confirmation, for an account that may publish. */
export async function publishNow(page: Page) {
  await page.getByRole('main').getByRole('button', { name: 'Publish', exact: true }).click()
  const dialog = page.getByRole('dialog', { name: 'Publish this story?' })
  await dialog.getByRole('button', { name: 'Publish', exact: true }).click()
  await expect(dialog).toBeHidden()
}

export async function chooseMove(page: Page, label: string | RegExp) {
  await page.getByRole('main').getByRole('button', { name: 'More ways to publish' }).click()
  await page.getByRole('menuitem', { name: label }).click()
}

/** Opens a folded section of the details panel. Chromium does not give <summary> a role, so it is found by its text. */
export async function openSection(panel: Locator, title: string) {
  const section = panel.locator('details', { has: panel.page().locator('summary', { hasText: title }) })
  if ((await section.getAttribute('open')) === null) await section.locator('summary').click()
}
