import type { PostLock, PostMeta, SEOFields } from '../types'
import type { MockContext, MockRoute } from './m3'
import { Refused } from './newsroom'

/**
 * Mock routes of package I. Profiles with hasCompanion have the plugin (in the
 * "several" scenario The Harbour Post and जनपद समाचार; see review.ts); the
 * others do not. On The Harbour Post someone edits its first story on the site.
 */
export function companionRoutes(ctx: MockContext): MockRoute[] {
  const profileOf = (postId: string) => postId.slice(0, postId.lastIndexOf('-'))
  const editors: Record<string, string> = { 'p-harbour': 'Ravi Kumar', 'p-hindi': 'सुनीता यादव' }

  function lockOf(postId: string): PostLock {
    const profileId = profileOf(postId)
    const post = ctx.desk(profileId).posts.find((p) => p.id === postId)
    if (!post) throw new Refused(404, 'not_found', 'That item no longer exists.')
    if (!ctx.profile(profileId).hasCompanion)
      throw new Refused(422, 'no_companion', 'This needs the NewsDesk plugin on the site.', {
        code: 'no_companion', severity: 'warning', title: 'The NewsDesk plugin is not on this site',
        detail: 'This needs the free NewsDesk Companion plugin on the WordPress site.', fix: 'Ask your site admin to install it, then refresh the profile.',
      })
    if (!ctx.reachable(profileId)) return { known: false, held: false, userId: 0, name: '', since: null }
    if (!post.wpId)
      throw new Refused(422, 'not_on_site_yet', 'The story is not on the site yet.', {
        code: 'not_on_site_yet', severity: 'warning', title: 'The story is not on the site yet', detail: '', fix: 'Save it on the site first.',
      })
    const held = postId === `${profileId}-s1` && !!editors[profileId]
    return held
      ? { known: true, held, userId: 31, name: editors[profileId]!, since: new Date(Date.now() - 40_000).toISOString() }
      : { known: true, held: false, userId: 0, name: '', since: null }
  }

  // Stories already on sites with the plugin know their SEO plugin, as after a sync.
  for (const [profileId, plugin] of [['p-harbour', 'yoast'], ['p-hindi', 'rankmath']] as const) {
    let posts
    try {
      posts = ctx.desk(profileId).posts
    } catch {
      continue // not in this scenario
    }
    for (const p of posts) {
      if (!p.wpId || (p.meta as PostMeta).seo) continue
      const seo: SEOFields = { plugin, title: '', description: '', focusKeyword: '' }
      if (p.id === `${profileId}-s1`) Object.assign(seo, { title: `${p.title} | Live updates`, description: 'The latest from our reporters, updated through the day.', focusKeyword: 'live updates' })
      p.meta = { ...p.meta, seo }
    }
  }

  return [
    ['GET', /^posts\/([^/]+)\/lock$/, (id) => lockOf(id)],
    ['POST', /^posts\/([^/]+)\/lock$/, (id) => lockOf(id)],
    [
      'GET',
      /^companion\.zip$/,
      () =>
        new Response(new Blob(['PK mock plugin'], { type: 'application/zip' }), {
          headers: { 'Content-Type': 'application/zip', 'Content-Disposition': 'attachment; filename=newsdesk-companion.zip' },
        }),
    ],
  ]
}
