import { Editor } from '@tiptap/core'
import { EditorState, TextSelection } from '@tiptap/pm/state'
import { describe, expect, it } from 'vitest'
import { parseStory, writeStory } from './convert'
import { schemaExtensions } from './schema'

const LIST = '<!-- wp:list -->\n<ul class="wp-block-list"><!-- wp:list-item -->\n<li>one</li>\n<!-- /wp:list-item --></ul>\n<!-- /wp:list -->'

function setup(content: string) {
  const editor = new Editor({ element: document.createElement('div'), injectCSS: false, extensions: schemaExtensions })
  const story = parseStory(content, editor.schema)
  editor.view.updateState(EditorState.create({ doc: story.doc, plugins: editor.state.plugins }))
  const press = (key: string, shiftKey = false) =>
    editor.view.someProp('handleKeyDown', (f) => f(editor.view, new KeyboardEvent('keydown', { key, shiftKey })))
  const endOf = (text: string) => {
    let at = -1
    editor.state.doc.descendants((n, pos) => {
      if (n.isText && n.text === text) at = pos + text.length
    })
    editor.view.dispatch(editor.state.tr.setSelection(TextSelection.create(editor.state.doc, at)))
  }
  const type = (text: string) => editor.view.dispatch(editor.state.tr.insertText(text))
  return { editor, press, endOf, type, content: () => writeStory(editor.state, story) }
}

describe('lists', () => {
  it('Enter starts the next item', () => {
    const e = setup(LIST)
    e.endOf('one')
    expect(e.press('Enter')).toBe(true)
    e.type('two')
    const out = e.content()
    expect(out).toContain('<li>one</li>')
    expect(out).toContain('<li>two</li>')
    expect(out.match(/<!-- wp:list-item -->/g)).toHaveLength(2)
  })

  it('Enter on an empty item leaves the list', () => {
    const e = setup(LIST)
    e.endOf('one')
    e.press('Enter')
    e.press('Enter')
    e.type('after')
    const out = e.content()
    expect(out.match(/<li>/g)).toHaveLength(1)
    expect(out).toMatch(/<\/ul>\n<!-- \/wp:list -->\n\n<!-- wp:paragraph -->\n<p>after<\/p>/)
  })

  it('Tab nests an item under the one before, Shift-Tab takes it out again', () => {
    const e = setup(LIST)
    e.endOf('one')
    e.press('Enter')
    e.type('two')
    expect(e.press('Tab')).toBe(true)
    expect(e.content()).toMatch(/<li>one<!-- wp:list -->\n<ul[^>]*><!-- wp:list-item -->\n<li>two<\/li>/)
    e.press('Tab', true)
    expect(e.content().match(/<!-- wp:list -->/g)).toHaveLength(1)
  })

  it('leaves a story without lists alone', () => {
    const e = setup('<!-- wp:paragraph -->\n<p>text</p>\n<!-- /wp:paragraph -->')
    e.endOf('text')
    expect(e.press('Tab')).toBeFalsy() // not handled: focus moves on as usual
  })
})
