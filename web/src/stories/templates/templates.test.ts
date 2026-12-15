import { TextSelection } from '@tiptap/pm/state'
import { describe, expect, it } from 'vitest'
import { instructionRanges } from '../../editor/instructions'
import { findInstructions } from '../../editor/instructionText'
import { plainText } from '../../editor/text'
import { load, makeEditor } from '../../editor/testing'
import { writeStory } from '../../editor/convert'
import { findTemplate, kinds, languagesOf, templates } from './templates'

describe('story templates', () => {
  it('has every kind in English and Hindi, and breaking news in Hinglish', () => {
    for (const { kind } of kinds) expect(languagesOf(kind)).toEqual(expect.arrayContaining(['en', 'hi']))
    expect(languagesOf('breaking')).toContain('hinglish')
    expect(templates).toHaveLength(9)
  })

  it.each(templates.map((t) => [t.id, t] as const))('%s comes back from the editor byte for byte', (_, t) => {
    const story = load(t.content)
    expect(story.doc.childCount).toBeGreaterThan(2)
    expect(writeStory({ doc: story.doc }, story)).toBe(t.content)
    expect(story.doc.child(0).type.name).toBe('paragraph')
    expect(t.content).toContain('<!-- wp:heading -->')
  })

  it('writes Hindi templates in Devanagari and the Hinglish one in Latin letters', () => {
    expect(plainText(findTemplate('match', 'hi')!.content)).toMatch(/^[ऀ-ॿ\s\p{P}\d[\]]+$/u)
    expect(plainText(findTemplate('breaking', 'hinglish')!.content)).not.toMatch(/[ऀ-ॿ]/)
  })

  it('marks every instruction so the checklist finds it', () => {
    for (const t of templates) {
      const text = plainText(t.content)
      const marked = findInstructions(text)
      expect(marked.length).toBeGreaterThan(1)
      // Everything that is not a heading is an instruction.
      const paragraphs = text.split('\n\n').filter((_, i) => load(t.content).doc.child(i).type.name === 'paragraph')
      expect(paragraphs.every((p) => findInstructions(p).join('') === p)).toBe(true)
    }
  })

  it('leaves nothing of an instruction once the writer replaces it', () => {
    const { editor, content } = makeEditor(findTemplate('breaking', 'en')!.content)
    // What a click on an instruction selects, then typing over it.
    const [first] = instructionRanges(editor.state.doc)
    editor.view.dispatch(editor.state.tr.setSelection(TextSelection.create(editor.state.doc, first!.from, first!.to)))
    editor.view.dispatch(editor.state.tr.insertText('The harbour bridge closed at noon.'))
    const out = content()
    expect(out).toContain('<p>The harbour bridge closed at noon.</p>')
    expect(findInstructions(plainText(out))).toHaveLength(findInstructions(plainText(findTemplate('breaking', 'en')!.content)).length - 1)
    // Every instruction replaced: no marks at all reach WordPress.
    for (const r of instructionRanges(editor.state.doc).reverse()) editor.view.dispatch(editor.state.tr.insertText('Text.', r.from, r.to))
    expect(content()).not.toMatch(/\[\[|\]\]/)
  })

  it('finds the instructions in the editor’s document, in Hindi too', () => {
    const { editor } = makeEditor(findTemplate('obituary', 'hi')!.content)
    const ranges = instructionRanges(editor.state.doc)
    expect(ranges.length).toBe(findInstructions(plainText(findTemplate('obituary', 'hi')!.content)).length)
    expect(editor.state.doc.textBetween(ranges[0]!.from, ranges[0]!.to)).toMatch(/^\[\[पूरा नाम.*\]\]$/)
  })
})
