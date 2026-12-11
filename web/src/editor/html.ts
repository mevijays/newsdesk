// Reading and writing HTML. Parsing happens in a <template>, where nothing loads or runs.

export type HtmlAttrs = Record<string, string>

export function parseHtml(html: string): DocumentFragment {
  const template = document.createElement('template')
  template.innerHTML = html
  return template.content
}

export const escapeText = (text: string) =>
  text.replace(/[&<>\u00a0]/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;' })[c] ?? '&nbsp;')

export const escapeAttr = (value: string) =>
  value.replace(/[&<>"]/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;' })[c] ?? '&quot;')

export const readAttrs = (el: Element): HtmlAttrs => Object.fromEntries([...el.attributes].map((a) => [a.name, a.value]))

export const openTag = (tag: string, attrs: HtmlAttrs | null) =>
  `<${tag}${Object.entries(attrs ?? {})
    .map(([name, value]) => ` ${name}="${escapeAttr(value)}"`)
    .join('')}>`

/** The attributes with classes added and removed. An empty class attribute is left out. */
export function withClasses(attrs: HtmlAttrs, add: string[], remove: (name: string) => boolean): HtmlAttrs {
  const kept = (attrs.class ?? '').split(/\s+/).filter((c) => c && !remove(c))
  const { class: _, ...rest } = attrs
  const all = [...kept, ...add.filter((c) => !kept.includes(c))].join(' ')
  return all ? { class: all, ...rest } : rest
}

/** Sets or removes one property of a style attribute and keeps the others as they are written. */
export function withStyle(attrs: HtmlAttrs, property: string, value: string | null): HtmlAttrs {
  const { style = '', ...rest } = attrs
  const kept = style.split(';').filter((s) => s.trim() && s.split(':')[0]!.trim().toLowerCase() !== property)
  if (value !== null) kept.push(`${property}:${value}`)
  return kept.length ? { ...rest, style: kept.join(';') } : rest
}

export const isElement = (node: Node): node is Element => node.nodeType === 1
export const tagOf = (el: Element) => el.tagName.toLowerCase()

/** True if the node is white space that a browser does not show between blocks. */
export const isBlank = (node: Node) => node.nodeType === 3 && !/[^ \t\n\r\f]/.test(node.nodeValue!)

/**
 * The address if it may be used in a link, else null. Browsers ignore control characters and leading
 * spaces in "java\nscript:", so they are ignored here as well.
 */
export function safeHref(href: string): string | null {
  const bare = href.replace(/[\u0000-\u0020\u007f-\u00a0\u00ad\u200b-\u200f\u2028\u2029\ufeff]/g, '')
  const scheme = /^([^/?#]*?):/.exec(bare)?.[1]
  return bare && (!scheme || /^(https?|mailto|tel|sms)$/i.test(scheme)) ? href.trim() : null
}

export const isWebAddress = (text: string) => /^https?:\/\/[^\s<>"]+$/i.test(text) && URL.canParse(text)
