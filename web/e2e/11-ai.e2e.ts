// AI help against the local Ollama endpoint (OpenAI-compatible, no key, slow on CPU). Only
// behaviour is checked, never wording: suggestions appear, accept changes the right place,
// reject leaves the text, a rewrite shows a comparison and changes nothing by itself.
import { AI_MODEL, AI_URL, SITES } from './support/env.ts'
import { expect, test, uniqueTitle, useDesk } from './support/fixtures.ts'
import { details, editorBox, getStory, headlineBox, newStory, toasts, waitStory } from './support/story.ts'

const AI_TIMEOUT = 240_000

async function aiReachable() {
  try {
    const res = await fetch(`${AI_URL}/models`, { signal: AbortSignal.timeout(5_000) })
    return res.ok && (await res.text()).includes(AI_MODEL)
  } catch {
    return false
  }
}

test.describe('AI help', () => {
  const desk = useDesk([[SITES.wp72, 'editor']], { sync: false })
  const text = 'The goverment anounced a new polcy for farmers on Monday. It will start next month.'
  let id = ''

  test.beforeAll(async () => {
    test.skip(!(await aiReachable()), `no ${AI_MODEL} at ${AI_URL}`)
  })

  test('set up the AI address and test the connection', async () => {
    test.setTimeout(AI_TIMEOUT)
    const { page } = desk
    await page.goto(`/p/${desk.profiles[0]!.id}/settings`)
    await page.getByRole('textbox', { name: 'Address' }).fill(AI_URL)
    await page.getByRole('combobox', { name: 'Model' }).fill(AI_MODEL)
    await page.getByRole('button', { name: 'Test connection' }).click()
    await expect(page.getByText('It works.')).toBeVisible({ timeout: AI_TIMEOUT })
    await page.getByRole('button', { name: 'Save', exact: true }).click()
    await expect(toasts(page)).toContainText('AI settings saved')
  })

  /** Runs the check and waits for its answer; returns the suggestion items. */
  async function check(page: import('@playwright/test').Page) {
    const panel = page.getByRole('complementary', { name: 'AI suggestions' })
    if (await panel.isVisible()) await panel.getByRole('button', { name: 'Close suggestions' }).click()
    await page.getByRole('main').getByRole('button', { name: 'AI' }).click()
    await page.getByRole('menuitem', { name: 'Check spelling and grammar' }).click()
    const summary = panel.getByText(/suggestions? left|No suggestions/)
    await expect(summary).toBeVisible({ timeout: AI_TIMEOUT })
    test.info().annotations.push({ type: 'AI answer', description: await summary.innerText() })
    return { panel, items: panel.getByRole('listitem') }
  }

  test('spelling suggestions: reject leaves the text, accept changes the right place', async () => {
    test.setTimeout(3 * AI_TIMEOUT)
    const { page } = desk
    id = await newStory(desk, desk.profiles[0]!)
    // No headline yet: with one, qwen2.5:1.5b tends to look only at the headline (see the next test).
    await editorBox(page).click()
    await page.keyboard.type(text)
    await details(page).getByLabel('Story language').selectOption('en')
    await waitStory(desk, id, (s) => (s.content ?? '').includes('next month.'), 'saved')

    let { panel, items } = await check(page)
    expect(await items.count(), 'suggestions for three misspellings').toBeGreaterThan(0)
    await items.first().getByRole('button', { name: 'Reject' }).click()
    await expect(items.first()).toContainText('Rejected')
    await expect(editorBox(page)).toHaveText(text)
    await page.waitForTimeout(1500)
    expect((await getStory(desk, id)).content).toContain(text)

    ;({ panel, items } = await check(page))
    expect(await items.count(), 'suggestions the second time').toBeGreaterThan(0)
    const first = items.first()
    const [, find, replace] = /replace (.+) with (.+?)\. /.exec((await first.getAttribute('aria-label')) ?? '') ?? []
    await first.getByRole('button', { name: 'Accept' }).click()
    await expect(first).toContainText('Accepted')
    const after = (await editorBox(page).innerText()).trim()
    expect(after).not.toBe(text)
    const unquote = (q = '') => q.replace(/^[“"]|[”"]$/g, '')
    if (find && replace && text.includes(unquote(find))) {
      // The replacement sits where the found words were; the text around it is the same.
      const at = text.indexOf(unquote(find))
      expect(after).toBe(text.slice(0, at) + unquote(replace) + text.slice(at + unquote(find).length))
    }
    await waitStory(desk, id, (s) => !(s.content ?? '').includes(text), 'accepted change saved')
    await panel.getByRole('button', { name: 'Close suggestions' }).click()
    await headlineBox(page).fill(uniqueTitle('Farm policy'))
  })

  test('a story with a headline is checked, and every suggestion matches its text', async () => {
    // Where a suggestion lands is tested in internal/ai (place_test.go). Here, with a real model:
    // the check finishes, and each suggestion quotes words that are in the headline or the text.
    // qwen2.5:1.5b often answers with the headline unchanged; that is not counted as left out.
    test.setTimeout(AI_TIMEOUT + 60_000)
    const { page } = desk
    const story = await newStory(desk, desk.profiles[0]!)
    const headline = uniqueTitle('Farm policy')
    await headlineBox(page).fill(headline)
    await editorBox(page).click()
    await page.keyboard.type(text)
    await details(page).getByLabel('Story language').selectOption('en')
    await waitStory(desk, story, (s) => (s.content ?? '').includes('next month.'), 'saved')
    const { items } = await check(page)
    for (const item of await items.all()) {
      const [, find] = /replace (.+) with /.exec((await item.getAttribute('aria-label')) ?? '') ?? []
      const words = (find ?? '').replace(/^[“"]|[”"]$/g, '')
      expect(headline.includes(words) || text.includes(words), `"${words}" is in the story`).toBe(true)
    }
  })

  test('rewrite shows a comparison and changes nothing until accepted', async () => {
    test.setTimeout(AI_TIMEOUT + 60_000)
    const { page } = desk
    const before = (await getStory(desk, id)).content
    await page.getByRole('main').getByRole('button', { name: 'AI' }).click()
    await page.getByRole('menuitem', { name: 'Make shorter' }).click()
    const dialog = page.getByRole('dialog', { name: 'Shorter version' })
    await expect(dialog.getByText('Nothing changes in the story until you accept it.')).toBeVisible()
    await expect(dialog.getByRole('button', { name: 'Replace the story text' })).toBeVisible({ timeout: AI_TIMEOUT })
    await expect(dialog.getByRole('heading', { name: 'Original' })).toBeVisible()
    await expect(dialog.getByRole('heading', { name: 'Shorter version' }).last()).toBeVisible()
    // Finished, but not applied.
    expect((await getStory(desk, id)).content).toBe(before)
    await dialog.getByRole('button', { name: 'Cancel' }).click()
    await expect(dialog).toBeHidden()
    await page.waitForTimeout(1500)
    expect((await getStory(desk, id)).content).toBe(before)
  })
})
