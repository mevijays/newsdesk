import { describe, expect, it } from 'vitest'
import { classicToBlocks, cleanHref, pastedHtml, pastedText } from './clean'
import { writeBlock } from './convert'
import { storySchema } from './schema'

const schema = storySchema()
const markup = (nodes: ReturnType<typeof pastedText>) => nodes.map(writeBlock).join('\n\n')
const html = (input: string) => markup(pastedHtml(input, schema).nodes)

describe('pasted HTML', () => {
  it('cleans Google Docs', () => {
    const out = html(
      '<meta charset="utf-8"><b style="font-weight:normal;" id="docs-internal-guid-1"><h1 dir="ltr"><span style="font-size:20pt;color:#f00">Title</span></h1><p dir="ltr"><span style="font-weight:700">Bold</span> and <span style="font-style:italic">italic</span> <a href="https://www.google.com/url?q=https://e.com/a?utm_source%3Dx%26id%3D3&amp;sa=D">link</a></p><p><br></p></b>',
    )
    expect(out).toBe(
      '<!-- wp:heading -->\n<h2 class="wp-block-heading">Title</h2>\n<!-- /wp:heading -->\n\n<!-- wp:paragraph -->\n<p><strong>Bold</strong> and <em>italic</em> <a href="https://e.com/a?id=3">link</a></p>\n<!-- /wp:paragraph -->',
    )
  })

  it('turns Word list paragraphs into lists and drops Word styling', () => {
    const out = html(
      '<p class="MsoListParagraphCxSpFirst" style="mso-list:l0 level1 lfo1"><span style="mso-list:Ignore">·<span style="font:7pt">&nbsp;</span></span><span style="font-family:Calibri">First</span></p><p class="MsoListParagraphCxSpLast" style="mso-list:l0 level1 lfo1"><span style="mso-list:Ignore">·</span>Second</p><p class="MsoNormal"><o:p>&nbsp;</o:p></p><p class="MsoNormal"><b>Bold</b> text</p>',
    )
    expect(out).toContain('<li>First</li>')
    expect(out).toContain('<li>Second</li>')
    expect(out).toContain('<p><strong>Bold</strong> text</p>')
    expect(out).not.toMatch(/Mso|mso|Calibri|·|<o:p/)
  })

  it('keeps tables and drops scripts, pictures and colours from web pages', () => {
    const result = pastedHtml('<div style="color:red"><p>Text <font color="red">red</font></p><script>x()</script><img src="https://a.test/i.jpg"><table><tr><th>A</th></tr><tr><td>1</td></tr></table></div>', schema)
    const out = markup(result.nodes)
    expect(out).toContain('<p>Text red</p>')
    expect(out).toContain('<thead><tr><th>A</th></tr></thead><tbody><tr><td>1</td></tr></tbody>')
    expect(out).not.toMatch(/script|color|<img/)
    expect(result.dropped).toBe(1)
  })

  it('refuses unsafe link addresses', () => {
    expect(html('<p><a href="javascript:alert(1)">x</a> <a href=" jav&#x09;ascript:alert(1)">y</a></p>')).toBe('<!-- wp:paragraph -->\n<p>x y</p>\n<!-- /wp:paragraph -->')
    expect(cleanHref('https://www.google.com/url?q=https://e.com/&sa=D')).toBe('https://e.com/')
  })
})

describe('pasted text', () => {
  it('reads WhatsApp formatting and lists', () => {
    expect(markup(pastedText('*Breaking:* _rain_ ~old~\n\n- one\n- two\n1. a\n2. b', schema))).toBe(
      '<!-- wp:paragraph -->\n<p><strong>Breaking:</strong> <em>rain</em> <s>old</s></p>\n<!-- /wp:paragraph -->\n\n' +
        '<!-- wp:list -->\n<ul class="wp-block-list"><!-- wp:list-item -->\n<li>one</li>\n<!-- /wp:list-item -->\n\n<!-- wp:list-item -->\n<li>two</li>\n<!-- /wp:list-item --></ul>\n<!-- /wp:list -->\n\n' +
        '<!-- wp:list {"ordered":true} -->\n<ol class="wp-block-list"><!-- wp:list-item -->\n<li>a</li>\n<!-- /wp:list-item -->\n\n<!-- wp:list-item -->\n<li>b</li>\n<!-- /wp:list-item --></ol>\n<!-- /wp:list -->',
    )
  })

  it('escapes what looks like HTML', () => {
    expect(markup(pastedText('<b>not bold</b> & more', schema))).toBe('<!-- wp:paragraph -->\n<p>&lt;b&gt;not bold&lt;/b&gt; &amp; more</p>\n<!-- /wp:paragraph -->')
  })
})

describe('classic text to blocks', () => {
  it('makes image blocks of captions and keeps unknown HTML and unsafe images locked', () => {
    const nodes = classicToBlocks(
      '[caption id="attachment_9" align="aligncenter" width="300"]<img class="size-medium wp-image-9" src="https://s.test/a.jpg" alt="A" /> Cap[/caption]\n\n<img src="javascript:alert(1)">\n\n<div class="x">box</div>\n\n<!--more-->',
      schema,
    )
    expect(nodes.map((n) => (n.type.name === 'locked' ? `locked:${n.attrs.name}` : n.type.name))).toEqual(['image', 'locked:html', 'locked:html', 'more'])
    expect(writeBlock(nodes[0]!)).toContain('<img src="https://s.test/a.jpg" alt="A" class="wp-image-9"/><figcaption class="wp-element-caption">Cap</figcaption>')
  })
})
