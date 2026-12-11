import { describe, expect, it } from 'vitest'
import { renderStory } from './render'

const render = (html: string) => renderStory(html, (src) => src.replace('newsdesk-media://', 'blob:local/'))

describe('renderStory', () => {
  it('lets nothing run', () => {
    const out = render(
      '<p onclick="x()">a<script>alert(1)</script><img src=x onerror="alert(2)"><a href="javascript:alert(3)">l</a><svg onload="alert(4)"></svg></p><style>p{}</style><form><input></form>',
    )
    expect(out).not.toMatch(/script|onerror|onclick|onload|javascript:|<style|<form|<input|<svg/i)
  })

  it('shows embeds and frames as links, never as frames', () => {
    const out = render(
      '<!-- wp:embed {"url":"https://youtu.be/a","providerNameSlug":"youtube"} -->\n<figure class="wp-block-embed"><div class="wp-block-embed__wrapper">\nhttps://youtu.be/a\n</div></figure>\n<!-- /wp:embed --><iframe src="https://evil.test/"></iframe>',
    )
    expect(out).not.toContain('<iframe')
    expect(out).toContain('https://youtu.be/a')
    expect(out).toContain('https://evil.test/')
  })

  it('maps image addresses, keeps safe ones and opens links in a new tab', () => {
    const out = render('<img src="newsdesk-media://m1" srcset="a 1x"><img src="http://plain.test/a.jpg"><a href="https://e.com">e</a>')
    expect(out).toContain('src="blob:local/m1"')
    expect(out).not.toContain('srcset')
    expect(out).toMatch(/<a [^>]*target="_blank"[^>]*>/)
    expect(out).toMatch(/rel="noopener noreferrer"/)
  })

  it('adds paragraphs to classic text', () => {
    expect(render('One\n\nTwo')).toBe('<p>One</p>\n<p>Two</p>')
  })
})
