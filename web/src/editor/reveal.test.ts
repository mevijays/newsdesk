import { NodeSelection } from '@tiptap/pm/state'
import { describe, expect, it } from 'vitest'
import { reveal } from './reveal'
import { makeEditor } from './testing'

const STORY = `<!-- wp:paragraph -->
<p>Read <a href="https://gone.example/a">the old report</a> and <a>this</a>.</p>
<!-- /wp:paragraph -->

<!-- wp:heading -->
<h2 class="wp-block-heading">Facts</h2>
<!-- /wp:heading -->

<!-- wp:heading -->
<h2 class="wp-block-heading"></h2>
<!-- /wp:heading -->

<!-- wp:image {"id":5} -->
<figure class="wp-block-image"><img src="https://news.example/a.jpg" alt="Rain" class="wp-image-5"/></figure>
<!-- /wp:image -->

<!-- wp:image {"id":6} -->
<figure class="wp-block-image"><img src="https://news.example/a.jpg" alt="" class="wp-image-6"/></figure>
<!-- /wp:image -->

<!-- wp:paragraph -->
<p>[[Second paragraph: who is affected.]]</p>
<!-- /wp:paragraph -->

<!-- wp:acme/live-score {"match":42} /-->`

const selected = (editor: ReturnType<typeof makeEditor>['editor']) => {
  const { from, to } = editor.state.selection
  return editor.state.doc.textBetween(from, to)
}

describe('reveal', () => {
  it('selects a link by its address, and a link without one', () => {
    const { editor } = makeEditor(STORY)
    expect(reveal(editor.view, { kind: 'link', href: 'https://gone.example/a' })).toBe(true)
    expect(selected(editor)).toBe('the old report')
    expect(reveal(editor.view, { kind: 'link', href: '' })).toBe(true)
    expect(selected(editor)).toBe('this')
  })

  it('selects the picture without a description, not the one with the same file that has one', () => {
    const { editor } = makeEditor(STORY)
    expect(reveal(editor.view, { kind: 'image', src: 'https://news.example/a.jpg' })).toBe(true)
    const sel = editor.state.selection as NodeSelection
    expect(sel.node.type.name).toBe('image')
    expect(sel.node.attrs.wp.parts.img.alt).toBe('')
  })

  it('puts the cursor in the empty heading and selects template text', () => {
    const { editor } = makeEditor(STORY)
    expect(reveal(editor.view, { kind: 'heading', index: 0 })).toBe(true)
    expect(editor.state.selection.$from.parent.type.name).toBe('heading')
    expect(editor.state.selection.$from.parent.textContent).toBe('')
    expect(reveal(editor.view, { kind: 'text', find: '[[Second paragraph: who is affected.]]' })).toBe(true)
    expect(selected(editor)).toBe('[[Second paragraph: who is affected.]]')
  })

  it('says when the place is not in the editable text', () => {
    const { editor, content } = makeEditor(STORY)
    expect(reveal(editor.view, { kind: 'link', href: 'https://elsewhere.example/' })).toBe(false)
    expect(reveal(editor.view, { kind: 'heading', index: 3 })).toBe(false)
    expect(content()).toBe(STORY)
  })
})
