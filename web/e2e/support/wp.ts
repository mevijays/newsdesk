import { execFile } from 'node:child_process'
import { promisify } from 'node:util'
import type { Site } from './env.ts'

const run = promisify(execFile)

/** Runs wp-cli in the site's tool container. Arguments are passed as they are, never through a shell. */
export async function wp(site: Site, ...args: string[]): Promise<string> {
  const { stdout } = await run('docker', ['exec', site.container, 'wp', '--path=/var/www/html', ...args], {
    maxBuffer: 64 << 20,
    timeout: 120_000,
  })
  return stdout.trim()
}

export async function wpJSON<T>(site: Site, ...args: string[]): Promise<T> {
  const out = await wp(site, ...args, '--format=json')
  return (out ? JSON.parse(out) : []) as T
}

const ALL_STATUSES = 'publish,draft,pending,future,private,trash,auto-draft,inherit'

export interface WPPost {
  ID: number
  post_title: string
  post_name: string
  post_status: string
  post_type: string
  post_date: string
  post_date_gmt: string
  post_modified: string
  post_author: string
}

/** Posts, revisions and attachments whose title, slug or file name carries the tag. */
export async function itemsTagged(site: Site, tag: string, types = 'post,attachment'): Promise<WPPost[]> {
  const items = await wpJSON<WPPost[]>(
    site,
    'post',
    'list',
    `--post_type=${types}`,
    `--post_status=${ALL_STATUSES}`,
    '--fields=ID,post_title,post_name,post_status,post_type,post_date,post_date_gmt,post_modified,post_author',
    '--posts_per_page=-1',
  )
  const files = types.includes('attachment') ? await attachmentFiles(site) : new Map<number, string>()
  return items.filter((p) => [p.post_title, p.post_name, files.get(p.ID) ?? ''].some((name) => tagged(name, tag)))
}

async function attachmentFiles(site: Site): Promise<Map<number, string>> {
  const rows = await wpJSON<{ ID: number; guid: string }[]>(
    site,
    'post',
    'list',
    '--post_type=attachment',
    '--post_status=inherit,private,trash',
    '--fields=ID,guid',
    '--posts_per_page=-1',
  )
  return new Map(rows.map((r) => [r.ID, r.guid]))
}

/** Names start with the tag; for files, the base name does. */
export function tagged(name: string, tag: string): boolean {
  const base = name.split('/').pop() ?? ''
  const t = tag.toLowerCase()
  return name.toLowerCase().startsWith(t) || base.toLowerCase().startsWith(t)
}

export async function postsTitled(site: Site, title: string): Promise<WPPost[]> {
  const items = await wpJSON<WPPost[]>(
    site,
    'post',
    'list',
    '--post_type=post',
    `--post_status=${ALL_STATUSES}`,
    '--fields=ID,post_title,post_name,post_status,post_type,post_date,post_date_gmt,post_modified,post_author',
    '--posts_per_page=-1',
  )
  return items.filter((p) => p.post_title.includes(title))
}

export async function postField(site: Site, id: number, field: string): Promise<string> {
  return wp(site, 'post', 'get', String(id), `--field=${field}`)
}

export async function postTerms(site: Site, id: number, taxonomy: 'category' | 'post_tag'): Promise<string[]> {
  const terms = await wpJSON<{ name: string }[]>(site, 'post', 'term', 'list', String(id), taxonomy, '--fields=name')
  return terms.map((t) => t.name)
}

export async function postMeta(site: Site, id: number, key: string): Promise<string> {
  return wp(site, 'post', 'meta', 'get', String(id), key).catch(() => '')
}

/** Seeded content counts: posts in every status but trash, and images. */
export async function seededCounts(site: Site): Promise<{ posts: number; images: number }> {
  const posts = Number(await wp(site, 'post', 'list', '--post_type=post', '--post_status=any', '--format=count'))
  const images = Number(await wp(site, 'post', 'list', '--post_type=attachment', '--post_status=inherit', '--format=count'))
  return { posts, images }
}

export async function statusCounts(site: Site): Promise<Record<string, number>> {
  const rows = await wpJSON<{ post_status: string }[]>(
    site,
    'post',
    'list',
    '--post_type=post',
    '--post_status=publish,draft,pending,future,private',
    '--fields=post_status',
    '--posts_per_page=-1',
  )
  const counts: Record<string, number> = {}
  for (const r of rows) counts[r.post_status] = (counts[r.post_status] ?? 0) + 1
  return counts
}

/** Deletes everything carrying the tag: posts (with their revisions, notes and meta), images with their files, and tags. */
export async function deleteTagged(site: Site, tag: string): Promise<number> {
  const items = await itemsTagged(site, tag)
  const ids = items.map((p) => String(p.ID))
  for (let i = 0; i < ids.length; i += 50) await wp(site, 'post', 'delete', ...ids.slice(i, i + 50), '--force')
  const terms = await wpJSON<{ term_id: number; name: string; slug: string }[]>(
    site,
    'term',
    'list',
    'post_tag',
    '--fields=term_id,name,slug',
    '--hide_empty=0',
  )
  const termIds = terms.filter((x) => tagged(x.name, tag) || tagged(x.slug, tag)).map((x) => String(x.term_id))
  if (termIds.length) await wp(site, 'term', 'delete', 'post_tag', ...termIds)
  return ids.length + termIds.length
}

/** The site's time zone name, for checking schedules. */
export const siteTimezone = (site: Site) => wp(site, 'option', 'get', 'timezone_string')
