import { Slice } from '@tiptap/pm/model'
import { TextSelection } from '@tiptap/pm/state'
import { describe, expect, it, vi } from 'vitest'
import { convertClassic } from './behaviour'
import { insertBlock, setKind, setLink, setTextAlign, setWp } from './commands'
import { findKey, replaceAll, setFind } from './find'
import { tableNode } from './items'
import { embedNode, galleryNode, imageNode, setImageAlign, setImageWidth } from './media'
import { blocksOf, fixtures, makeEditor, media } from './testing'
import type { Editor } from '@tiptap/core'

const STORY = `<!-- wp:paragraph {"dropCap":true,"className":"intro"} -->
<p class="has-drop-cap intro" id="top">First paragraph.</p>
<!-- /wp:paragraph -->

<!-- wp:paragraph -->
<p>Second <strong>paragraph</strong>.</p>
<!-- /wp:paragraph -->

<!-- wp:acme/live-score {"match":42} /-->`

/** Puts the cursor after the first appearance of the text. */
function caretAfter(editor: Editor, text: string) {
  let at = -1
  editor.state.doc.descendants((node, pos) => {
    if (at < 0 && node.isText && node.text!.includes(text)) at = pos + node.text!.indexOf(text) + text.length
  })
  expect(at).toBeGreaterThan(-1)
  editor.view.dispatch(editor.state.tr.setSelection(TextSelection.create(editor.state.doc, at)))
}

const lastBlock = (markup: string) => blocksOf(markup).at(-1)!

describe('editing', () => {
  it('changes only the block that was edited, keeping its attributes', () => {
    const { editor, content } = makeEditor(STORY)
    caretAfter(editor, 'First paragraph')
    editor.view.dispatch(editor.state.tr.insertText(' Edited & <ok>'))
    expect(content()).toBe(
      STORY.replace('<p class="has-drop-cap intro" id="top">First paragraph.</p>', '<p class="has-drop-cap intro" id="top">First paragraph Edited &amp; &lt;ok&gt;.</p>'),
    )
    editor.commands.undo()
    expect(content()).toBe(STORY)
  })

  it('turns a paragraph into each kind of block as WordPress saves it', () => {
    const cases: [Parameters<typeof setKind>[1], string][] = [
      ['heading2', '<!-- wp:heading -->\n<h2 class="wp-block-heading">Second <strong>paragraph</strong>.</h2>\n<!-- /wp:heading -->'],
      ['heading4', '<!-- wp:heading {"level":4} -->\n<h4 class="wp-block-heading">Second <strong>paragraph</strong>.</h4>\n<!-- /wp:heading -->'],
      [
        'bulletList',
        '<!-- wp:list -->\n<ul class="wp-block-list"><!-- wp:list-item -->\n<li>Second <strong>paragraph</strong>.</li>\n<!-- /wp:list-item --></ul>\n<!-- /wp:list -->',
      ],
      [
        'quote',
        '<!-- wp:quote -->\n<blockquote class="wp-block-quote"><!-- wp:paragraph -->\n<p>Second <strong>paragraph</strong>.</p>\n<!-- /wp:paragraph --></blockquote>\n<!-- /wp:quote -->',
      ],
      ['pullquote', '<!-- wp:pullquote -->\n<figure class="wp-block-pullquote"><blockquote><p>Second <strong>paragraph</strong>.</p></blockquote></figure>\n<!-- /wp:pullquote -->'],
      ['code', '<!-- wp:code -->\n<pre class="wp-block-code"><code>Second paragraph.</code></pre>\n<!-- /wp:code -->'],
    ]
    for (const [kind, expected] of cases) {
      const { editor, content } = makeEditor(STORY)
      caretAfter(editor, 'Second')
      expect(setKind(editor, kind)).toBe(true)
      const out = content()
      expect(out, kind).toContain(expected)
      expect(out.startsWith(STORY.slice(0, STORY.indexOf('<!-- wp:paragraph -->\n<p>Second')))).toBe(true)
      expect(out.endsWith('<!-- wp:acme/live-score {"match":42} /-->')).toBe(true)
    }
  })

  it('writes links and alignment as WordPress does', () => {
    const { editor, content } = makeEditor(STORY)
    caretAfter(editor, 'Second')
    editor.view.dispatch(editor.state.tr.setSelection(TextSelection.create(editor.state.doc, editor.state.selection.from - 6, editor.state.selection.from)))
    setLink(editor, 'https://example.com/a?b=1&c=2', true)
    setTextAlign(editor, 'center')
    expect(content()).toContain(
      '<!-- wp:paragraph {"align":"center"} -->\n<p class="has-text-align-center"><a href="https://example.com/a?b=1&amp;c=2" target="_blank" rel="noopener">Second</a> <strong>paragraph</strong>.</p>',
    )
  })

  it('inserts images with placeholders before upload and real IDs after', () => {
    const { editor, content } = makeEditor('')
    insertBlock(editor, [imageNode(editor.schema, media()), imageNode(editor.schema, media({ id: 'm2', wpId: 77, remoteUrl: 'https://site.test/a.jpg', credit: '' }))])
    const out = content()
    expect(out).toContain(
      '<!-- wp:image {"id":"nd:m1","sizeSlug":"full","linkDestination":"none"} -->\n<figure class="wp-block-image size-full"><img src="newsdesk-media://m1" alt="Flooded road" class="wp-image-nd:m1"/><figcaption class="wp-element-caption">Water on the main road. Photo: A. Rao</figcaption></figure>\n<!-- /wp:image -->',
    )
    expect(out).toContain('<!-- wp:image {"id":77,"sizeSlug":"full","linkDestination":"none"} -->\n<figure class="wp-block-image size-full"><img src="https://site.test/a.jpg" alt="Flooded road" class="wp-image-77"/><figcaption class="wp-element-caption">Water on the main road.</figcaption></figure>')
    const pos = 0
    setWp(editor, pos, (wp) => setImageWidth(setImageAlign(wp, 'right'), 300))
    expect(content()).toContain(
      '<!-- wp:image {"id":"nd:m1","sizeSlug":"full","linkDestination":"none","align":"right","width":"300px","height":"auto"} -->\n<figure class="wp-block-image size-full alignright is-resized"><img src="newsdesk-media://m1" alt="Flooded road" class="wp-image-nd:m1" style="width:300px;height:auto"/>',
    )
  })

  it('writes new galleries, tables, embeds, separators and read-more breaks', () => {
    const { editor, content } = makeEditor('')
    const s = editor.schema
    insertBlock(editor, [
      galleryNode(s, [media(), media({ id: 'm2' })]),
      tableNode(s),
      embedNode(s, 'https://x.com/someone/status/1')!,
      embedNode(s, 'https://youtu.be/abc')!,
      s.nodes.separator!.create(),
      s.nodes.more!.create(),
    ])
    const names = blocksOf(content()).map((b) => b.name)
    expect(names).toEqual(['gallery', 'table', 'embed', 'embed', 'separator', 'more'])
    const out = content()
    expect(out).toContain('<!-- wp:gallery {"linkTo":"none"} -->\n<figure class="wp-block-gallery has-nested-images columns-default is-cropped"><!-- wp:image')
    expect(out).toContain(
      '<!-- wp:embed {"url":"https://twitter.com/someone/status/1","type":"rich","providerNameSlug":"twitter","responsive":true} -->\n<figure class="wp-block-embed is-type-rich is-provider-twitter wp-block-embed-twitter"><div class="wp-block-embed__wrapper">\nhttps://twitter.com/someone/status/1\n</div></figure>',
    )
    expect(out).toContain('wp-embed-aspect-16-9 wp-has-aspect-ratio')
    expect(out).toContain('<!-- wp:separator -->\n<hr class="wp-block-separator has-alpha-channel-opacity"/>\n<!-- /wp:separator -->')
    expect(out).toContain('<!-- wp:more -->\n<!--more-->\n<!-- /wp:more -->')
    expect(embedNode(s, 'https://example.com/video')).toBeNull()
  })

  it('replaces everywhere in one undo step, matching either nukta form', () => {
    const decomposed = 'ज़'
    const { editor, content } = makeEditor(`<!-- wp:paragraph -->\n<p>इंतज़ार और इंत${decomposed}ार</p>\n<!-- /wp:paragraph -->`)
    setFind(editor.view, { query: 'इंतज़ार' })
    expect(findKey.getState(editor.state)!.matches).toHaveLength(2)
    expect(replaceAll(editor.view, 'प्रतीक्षा')).toBe(2)
    expect(content()).toContain('<p>प्रतीक्षा और प्रतीक्षा</p>')
    editor.commands.undo()
    expect(content()).toContain(`<p>इंतज़ार और इंत${decomposed}ार</p>`)
  })

  it('does not match a letter that continues with a nukta', () => {
    const { editor } = makeEditor('<!-- wp:paragraph -->\n<p>फ़ैसला ज़रूरी, जरूरी</p>\n<!-- /wp:paragraph -->')
    setFind(editor.view, { query: 'जरूरी' })
    expect(findKey.getState(editor.state)!.matches).toHaveLength(1)
  })

  it('converts classic text to blocks on request, and undo brings it back', () => {
    const classic = fixtures['wp72-292-round-trip-classic.html']!
    const { editor, content } = makeEditor(classic)
    convertClassic(editor, 0)
    const names = blocksOf(content()).map((b) => b.name)
    expect(names).toContain('more')
    expect(names).toContain('shortcode')
    expect(names.every((n) => n !== 'freeform')).toBe(true)
    editor.commands.undo()
    expect(content()).toBe(classic)
  })

  it('keeps a story with classic text classic, but wraps it in paragraphs once blocks are added', () => {
    const { editor, content } = makeEditor('One\n\nTwo')
    expect(content()).toBe('One\n\nTwo')
    insertBlock(editor, editor.schema.nodes.separator!.create(), editor.state.doc.content.size)
    expect(lastBlock(content()).name).toBe('separator')
    expect(content().startsWith('<p>One</p>\n<p>Two</p>')).toBe(true)
  })

  it('links a selection when a web address is pasted over it, and offers an embed on an empty line', () => {
    const offer = vi.fn()
    const { editor, content } = makeEditor(STORY, {}, { offerEmbed: offer })
    caretAfter(editor, 'Second')
    const at = editor.state.selection.from
    editor.view.dispatch(editor.state.tr.setSelection(TextSelection.create(editor.state.doc, at - 6, at)))
    paste(editor, { 'text/plain': 'https://e.com/x' })
    expect(content()).toContain('<p><a href="https://e.com/x">Second</a> <strong>paragraph</strong>.</p>')

    editor.commands.setTextSelection(editor.state.doc.child(0).nodeSize - 1)
    editor.commands.splitBlock()
    paste(editor, { 'text/plain': 'https://youtu.be/abc' })
    expect(offer).toHaveBeenCalledWith(editor.state.doc.child(0).nodeSize, 'https://youtu.be/abc')
  })

  it('pastes HTML as plain text when asked to', () => {
    const { editor, content } = makeEditor('')
    editor.view.dom.dispatchEvent(new KeyboardEvent('keydown', { key: 'V', metaKey: true, shiftKey: true }))
    paste(editor, { 'text/html': '<h1>Big</h1>', 'text/plain': 'Big' })
    expect(content()).toBe('<!-- wp:paragraph -->\n<p>Big</p>\n<!-- /wp:paragraph -->')
  })

  it('starts a list when a paragraph begins with "- "', () => {
    const { editor, content } = makeEditor('')
    type('- ', editor)
    type('point', editor)
    expect(content()).toBe('<!-- wp:list -->\n<ul class="wp-block-list"><!-- wp:list-item -->\n<li>point</li>\n<!-- /wp:list-item --></ul>\n<!-- /wp:list -->')
  })
})

function paste(editor: Editor, data: Record<string, string>) {
  const event = Object.assign(new Event('paste'), { clipboardData: { getData: (t: string) => data[t] ?? '', files: [] } }) as unknown as ClipboardEvent
  expect(editor.view.someProp('handlePaste', (f) => f(editor.view, event, Slice.empty))).toBe(true)
}

/** Text typed by the user, which input rules see, unlike text inserted by code. */
function type(text: string, editor: Editor) {
  const { from, to } = editor.state.selection
  const done = editor.view.someProp('handleTextInput', (f) => f(editor.view, from, to, text, () => editor.state.tr.insertText(text, from, to)))
  if (!done) editor.view.dispatch(editor.state.tr.insertText(text, from, to))
}
