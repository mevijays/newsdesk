import { act, render, screen } from '@testing-library/react'
import { createRef } from 'react'
import { describe, expect, it, vi } from 'vitest'
import type { EditorHandle, EditorHost } from './contract'
import { StoryEditor } from './index'
import { fixtures, media } from './testing'

const host = (over: Partial<EditorHost> = {}): EditorHost => ({
  canUseImages: true,
  pickImages: async () => [],
  uploadImage: async () => media(),
  imageUrl: (src) => src,
  notify: vi.fn(),
  ...over,
})

describe('StoryEditor', () => {
  it('gives back an untouched story byte for byte, and inserts pictures', () => {
    const content = fixtures['wp72-293-round-trip-plugin.html']!
    const ref = createRef<EditorHandle>()
    const onChange = vi.fn()
    render(<StoryEditor ref={ref} content={content} loadKey="a" onChange={onChange} host={host()} lang="hi" />)
    expect(ref.current!.getContent()).toBe(content)
    expect(ref.current!.isComposing()).toBe(false)
    expect(screen.getByRole('toolbar', { name: 'Formatting' })).toBeInTheDocument()
    expect(screen.getByRole('textbox', { name: 'Story text' })).toHaveAttribute('lang', 'hi')
    expect(screen.getAllByText(/Plugin block: acme/)).toHaveLength(2)

    act(() => ref.current!.insertImages([media()]))
    expect(onChange).toHaveBeenCalled()
    expect(ref.current!.getContent()).toContain('<img src="newsdesk-media://m1" alt="Flooded road" class="wp-image-nd:m1"/>')
  })

  it('has no toolbar and no image button when it may not be used', () => {
    render(<StoryEditor content="<p>x</p>" loadKey="b" onChange={() => {}} host={host()} readOnly />)
    expect(screen.queryByRole('toolbar')).toBeNull()
    expect(screen.getByRole('textbox')).toHaveAttribute('contenteditable', 'false')
  })

  it('hides picture tools when the account cannot add pictures', () => {
    render(<StoryEditor content="" loadKey="c" onChange={() => {}} host={host({ canUseImages: false })} />)
    expect(screen.queryByRole('button', { name: 'Image' })).toBeNull()
  })
})
