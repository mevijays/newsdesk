import { describe, expect, it } from 'vitest'
import { autop } from './autop'
import cases from './fixtures/wpautop.json'

/** What a browser makes of the HTML: WordPress can leave stray </p> tags, which browsers turn into empty paragraphs. */
function shown(html: string) {
  const t = document.createElement('template')
  t.innerHTML = html
  t.content.querySelectorAll('p:empty, script').forEach((e) => e.remove())
  return t.innerHTML.replace(/>\s+</g, '><').replace(/\s+/g, ' ').trim()
}

describe('autop', () => {
  // Expected output: shortcode_unautop(wpautop()) in WordPress 7.2, as the_content shows classic text.
  it.each(cases as [string, string][])('matches WordPress for %j', (input, expected) => {
    expect(shown(autop(input))).toBe(shown(expected))
  })
})
