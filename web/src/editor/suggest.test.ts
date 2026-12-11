import { Editor } from '@tiptap/core'
import { EditorState, TextSelection } from '@tiptap/pm/state'
import { UndoRedo } from '@tiptap/extensions'
import { describe, expect, it } from 'vitest'
import { parseStory, writeStory } from './convert'
import { schemaExtensions } from './schema'
import * as s from './suggest'

const p = (text: string) => `<!-- wp:paragraph -->\n<p>${text}</p>\n<!-- /wp:paragraph -->`
const STORY = [
  p('Goverment says the the plan is ready. 😀 Officials <strong>recieved</strong> it.'),
  p('सरकार ने 👍🏽 योजना की घोशणा की। अधिकारीयों ने कहा।'),
  `<!-- wp:image {"id":5} -->\n<figure class="wp-block-image"><img src="https://x.test/a.jpg" alt="" class="wp-image-5"/></figure>\n<!-- /wp:image -->`,
  p('Mantri ne kaha ki yeh bahut zaruri hai. Their is no dout.'),
].join('\n\n')

function setup(content = STORY) {
  const editor = new Editor({ element: document.createElement('div'), injectCSS: false, extensions: [...schemaExtensions, UndoRedo, s.Suggestions] })
  const story = parseStory(content, editor.schema)
  editor.view.updateState(EditorState.create({ doc: story.doc, plugins: editor.state.plugins }))
  return { editor, view: editor.view, content: () => writeStory(editor.state, story) }
}

/** A suggestion for the first place of find in the block, as the service computes it. */
function mark(blocks: s.AIBlock[], key: string, find: string, id = find, kind = 'spelling'): s.SuggestionMark {
  const text = blocks.find((b) => b.key === key)!.text
  const start = text.indexOf(find)
  expect(start).toBeGreaterThan(-1)
  return { id, key, start, end: start + find.length, find, kind }
}

const textOf = (e: Editor) => e.state.doc.textBetween(0, e.state.doc.content.size, '\n', '￼')

describe('AI suggestions in the editor', () => {
  it('reads blocks without changing the story', () => {
    const { view, content } = setup()
    const blocks = s.readBlocks(view)
    expect(blocks.map((b) => b.key)).toEqual(['b0', 'b1', 'b2'])
    expect(blocks[1]!.text).toBe('सरकार ने 👍🏽 योजना की घोशणा की। अधिकारीयों ने कहा।')
    s.showSuggestions(view, [mark(blocks, 'b0', 'the the')])
    expect(content()).toBe(STORY)
  })

  it('applies suggestions at the right place in English, Hindi and Hinglish, keeping formatting, in one undo', () => {
    const { editor, view, content } = setup()
    const blocks = s.readBlocks(view)
    const marks = [
      mark(blocks, 'b0', 'Goverment'),
      mark(blocks, 'b0', 'the the', 'dup', 'grammar'),
      mark(blocks, 'b0', 'recieved'),
      mark(blocks, 'b1', 'घोशणा'),
      mark(blocks, 'b1', 'अधिकारीयों'),
      mark(blocks, 'b2', 'Their is', 'their', 'grammar'),
      mark(blocks, 'b2', 'dout'),
    ]
    expect(s.showSuggestions(view, marks)).toEqual([])
    expect(view.dom.querySelectorAll('.nd-suggest')).toHaveLength(7)
    const replace: Record<string, string> = { Goverment: 'Government', dup: 'the', recieved: 'received', घोशणा: 'घोषणा', अधिकारीयों: 'अधिकारियों', their: 'There is', dout: 'doubt' }
    const applied = s.applySuggestions(view, marks.map((m) => ({ id: m.id, find: m.find, replace: replace[m.id]! })))
    expect(applied).toHaveLength(7)
    expect(content()).toBe(
      [
        p('Government says the plan is ready. 😀 Officials <strong>received</strong> it.'),
        p('सरकार ने 👍🏽 योजना की घोषणा की। अधिकारियों ने कहा।'),
        STORY.split('\n\n')[2],
        p('Mantri ne kaha ki yeh bahut zaruri hai. There is no dout.'.replace('dout', 'doubt')),
      ].join('\n\n'),
    )
    expect(view.dom.querySelectorAll('.nd-suggest')).toHaveLength(0)
    editor.commands.undo()
    expect(content()).toBe(STORY)
  })

  it('follows edits made elsewhere while waiting, and marks changed text as outdated', () => {
    const { view, editor } = setup()
    const blocks = s.readBlocks(view)
    // The writer types at the start while the request runs.
    view.dispatch(view.state.tr.insertText('Breaking: ', 1))
    view.dispatch(view.state.tr.insertText('New paragraph text. ', view.state.doc.child(0).nodeSize + 1))
    const marks = [mark(blocks, 'b0', 'recieved'), mark(blocks, 'b1', 'घोशणा'), mark(blocks, 'b2', 'dout')]
    expect(s.showSuggestions(view, marks)).toEqual([])
    expect(s.applySuggestions(view, [{ id: 'recieved', find: 'recieved', replace: 'received' }])).toEqual(['recieved'])
    expect(textOf(editor)).toContain('Breaking: Goverment says the the plan is ready. 😀 Officials received it.')

    // Typing inside a highlighted word makes that suggestion outdated; the others still apply.
    let at = -1
    editor.state.doc.descendants((n, pos) => {
      if (n.isText && n.text!.includes('dout')) at = pos + n.text!.indexOf('dout') + 2
    })
    view.dispatch(view.state.tr.insertText('x', at))
    expect(s.outdatedSuggestions(view.state, ['घोशणा', 'dout'])).toEqual(['dout'])
    expect(s.applySuggestions(view, [{ id: 'dout', find: 'dout', replace: 'doubt' }])).toEqual([])
    expect(textOf(editor)).toContain('doxut')
    expect(s.applySuggestions(view, [{ id: 'घोशणा', find: 'घोशणा', replace: 'घोषणा' }])).toEqual(['घोशणा'])
  })

  it('reports suggestions for text that changed before they arrived', () => {
    const { view } = setup()
    const blocks = s.readBlocks(view)
    const m = mark(blocks, 'b0', 'Goverment')
    view.dispatch(view.state.tr.delete(1, 4))
    // The block was removed entirely in another case.
    const gone = mark(blocks, 'b2', 'dout')
    const b2 = view.state.doc.child(3)
    let pos = 0
    view.state.doc.forEach((n, offset) => {
      if (n === b2) pos = offset
    })
    view.dispatch(view.state.tr.delete(pos, pos + b2.nodeSize))
    expect(s.showSuggestions(view, [m, gone])).toEqual(['Goverment', 'dout'])
  })

  it('drops and clears highlights without touching the undo history', () => {
    const { view, editor } = setup()
    const blocks = s.readBlocks(view)
    s.showSuggestions(view, [mark(blocks, 'b0', 'Goverment'), mark(blocks, 'b2', 'dout')])
    s.focusSuggestion(view, 'dout')
    expect(view.dom.querySelector('.nd-suggest-current')?.textContent).toBe('dout')
    s.dropSuggestions(view, ['dout'])
    expect(view.dom.querySelectorAll('.nd-suggest')).toHaveLength(1)
    s.clearSuggestions(view)
    expect(view.dom.querySelectorAll('.nd-suggest')).toHaveLength(0)
    expect(editor.can().undo()).toBe(false)
  })

  it('replaces a selection with rewritten paragraphs, only while it is unchanged', () => {
    const { view, editor, content } = setup()
    const first = view.state.doc.child(0)
    view.dispatch(view.state.tr.setSelection(TextSelection.create(view.state.doc, 1, first.nodeSize - 1)))
    const source = s.selectionForRewrite(view)!
    expect(source).toMatchObject({ whole: false, objects: false, text: 'Goverment says the the plan is ready. 😀 Officials recieved it.' })
    expect(s.replaceForRewrite(view, source, 'The plan is ready.\n\nOfficials have it.')).toBe(true)
    expect(content().startsWith(p('The plan is ready.') + '\n\n' + p('Officials have it.'))).toBe(true)
    editor.commands.undo()
    expect(content()).toBe(STORY)

    view.dispatch(view.state.tr.setSelection(TextSelection.create(view.state.doc, 1, 10)))
    const again = s.selectionForRewrite(view)!
    view.dispatch(view.state.tr.insertText('Z', 3))
    expect(s.replaceForRewrite(view, again, 'Changed')).toBe(false)
  })

  it('rewrites the whole story block by block, keeping the picture', () => {
    const { view, editor, content } = setup()
    const source = s.storyForRewrite(view)!
    expect(source.text.split('\n\n')).toHaveLength(3)
    expect(s.replaceForRewrite(view, source, 'One.\n\nदो।\n\nThree.\n\nFour.')).toBe(true)
    const out = content()
    expect(out).toContain(p('One.'))
    expect(out).toContain(p('दो।'))
    expect(out.indexOf('wp:image')).toBeLessThan(out.indexOf('Three.'))
    expect(out.indexOf('Three.')).toBeLessThan(out.indexOf('Four.'))
    editor.commands.undo()
    expect(content()).toBe(STORY)

    // Fewer paragraphs: the rest go; the picture stays.
    const again = s.storyForRewrite(view)!
    expect(s.replaceForRewrite(view, again, 'Only one.')).toBe(true)
    expect(content()).toBe([p('Only one.'), STORY.split('\n\n')[2]].join('\n\n'))
  })
})
