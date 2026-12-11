// Images, galleries and embeds: making them and changing their settings.

import type { Node as PmNode, Schema } from '@tiptap/pm/model'
import type { Media } from '../api/types'
import { editJson, jsonOf, wpOf, type Wp } from './convert'
import { withClasses, withStyle, type HtmlAttrs } from './html'
import { writeJson } from './blocks'

export const MEDIA_URL = 'newsdesk-media://'

/** The address, ID and class of an image: the real ones once it is on the site, else placeholders (see internal/core/mediaref.go). */
const imageRef = (media: Media) =>
  media.wpId > 0
    ? { id: media.wpId as number | string, src: media.remoteUrl, cls: `wp-image-${media.wpId}` }
    : { id: `nd:${media.id}`, src: MEDIA_URL + media.id, cls: `wp-image-nd:${media.id}` }

export function captionText(media: Media) {
  return [media.caption.trim(), media.credit.trim()].filter(Boolean).join(' ')
}

export function imageNode(schema: Schema, media: Media): PmNode {
  const { id, src, cls } = imageRef(media)
  const wp: Wp = {
    json: writeJson({ id, sizeSlug: 'full', linkDestination: 'none' }),
    root: { class: 'wp-block-image size-full' },
    parts: { img: { src, alt: media.altText, class: cls } },
  }
  const caption = captionText(media)
  return schema.nodes.image!.create({ wp }, caption ? schema.text(caption) : null)
}

export function galleryNode(schema: Schema, items: Media[]): PmNode {
  return schema.nodes.gallery!.create(null, [...items.map((m) => imageNode(schema, m)), schema.nodes.caption!.create()])
}

/** Puts another picture into an image block. Caption, alignment and size stay. */
export function replaceImage(node: PmNode, media: Media): Wp {
  const wp = wpOf(node)!
  const { id, src, cls } = imageRef(media)
  const img = withClasses({ ...wp.parts?.img, src, alt: media.altText || (wp.parts?.img?.alt ?? '') }, [cls], (c) => c.startsWith('wp-image-'))
  const root = withClasses(wp.root, ['size-full'], (c) => c.startsWith('size-'))
  return { ...wp, json: editJson(wp.json, { id, sizeSlug: 'full' }), root, parts: { ...wp.parts, img } }
}

export const setAlt = (wp: Wp, alt: string): Wp => ({ ...wp, parts: { ...wp.parts, img: { ...wp.parts?.img, alt } } })

export type ImageAlign = 'none' | 'left' | 'center' | 'right' | 'wide' | 'full'

export function imageAlign(node: PmNode): ImageAlign {
  const align = jsonOf(node).align
  return typeof align === 'string' && /^(left|center|right|wide|full)$/.test(align) ? (align as ImageAlign) : 'none'
}

/** Also moves an image that still has the <div> of WordPress before 6.0 to today's form. */
export function setImageAlign(wp: Wp, align: ImageAlign): Wp {
  const { wrap: _, ...parts } = wp.parts ?? {}
  const root = withClasses(wp.root, align === 'none' ? ['wp-block-image'] : ['wp-block-image', `align${align}`], (c) => /^align/.test(c))
  return { ...wp, json: editJson(wp.json, { align: align === 'none' ? undefined : align }), root, parts }
}

export const imageWidth = (node: PmNode) => {
  const width = jsonOf(node).width
  return typeof width === 'string' ? parseInt(width) || null : typeof width === 'number' ? width : null
}

export function setImageWidth(wp: Wp, width: number | null): Wp {
  const px = width ? `${width}px` : null
  const img: HtmlAttrs = withStyle(withStyle({ ...wp.parts?.img }, 'width', px), 'height', px && 'auto')
  return {
    ...wp,
    json: editJson(wp.json, { width: px ?? undefined, height: px ? 'auto' : undefined }),
    root: withClasses(wp.root, px ? ['is-resized'] : [], (c) => c === 'is-resized'),
    parts: { ...wp.parts, img },
  }
}

/* Embeds */

interface Provider {
  slug: string
  name: string
  type: string
  match: RegExp
  aspect?: (url: URL) => string
  /** WordPress itself no longer shows these without a plugin. */
  needsPlugin?: boolean
}

const PROVIDERS: Provider[] = [
  {
    slug: 'youtube',
    name: 'YouTube',
    type: 'video',
    match: /^https?:\/\/((m|www)\.)?youtube\.com\/(watch|playlist|shorts\/|live\/)|^https?:\/\/youtu\.be\//i,
    aspect: (url) => (url.pathname.startsWith('/shorts/') ? 'wp-embed-aspect-9-16' : 'wp-embed-aspect-16-9'),
  },
  { slug: 'twitter', name: 'X (Twitter)', type: 'rich', match: /^https?:\/\/(www\.)?(twitter|x)\.com\/\w{1,15}\/status(es)?\/\d+/i },
  { slug: 'instagram', name: 'Instagram', type: 'rich', match: /^https?:\/\/(www\.)?instagram\.com\/(p|reel|tv)\//i, needsPlugin: true },
  { slug: 'facebook', name: 'Facebook', type: 'rich', match: /^https?:\/\/(www\.|m\.)?facebook\.com\//i, needsPlugin: true },
]

export const providerOf = (url: string) => PROVIDERS.find((p) => p.match.test(url)) ?? null

export const providerName = (slug: unknown) => PROVIDERS.find((p) => p.slug === slug)?.name ?? (slug ? String(slug) : 'Web page')

/** Writes the embed as the WordPress editor saves it once it has shown the preview. */
export function embedNode(schema: Schema, address: string): PmNode | null {
  const provider = providerOf(address)
  if (!provider) return null
  const parsed = new URL(address)
  // WordPress knows posts on X only by their old address.
  if (/^(www\.)?x\.com$/i.test(parsed.hostname)) parsed.hostname = 'twitter.com'
  const url = parsed.href
  const aspect = provider.aspect?.(parsed)
  const className = aspect && `${aspect} wp-has-aspect-ratio`
  const classes = ['wp-block-embed', `is-type-${provider.type}`, `is-provider-${provider.slug}`, `wp-block-embed-${provider.slug}`]
  const wp: Wp = {
    json: writeJson({ url, type: provider.type, providerNameSlug: provider.slug, responsive: true, ...(className && { className }) }),
    root: { class: [...classes, ...(className ? [className] : [])].join(' ') },
  }
  return schema.nodes.embed!.create({ wp })
}

export const needsPlugin = (url: string) => !!providerOf(url)?.needsPlugin
