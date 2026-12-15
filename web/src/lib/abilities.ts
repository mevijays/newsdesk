import type { RemoteUser } from '../api/types'

// WordPress roles can be renamed and customised, so only capabilities are read here.
export const can = (user: RemoteUser, capability: string) => user.capabilities?.[capability] === true

/** Approving means editing other people's stories and then publishing them. */
export const canReview = (user: RemoteUser) => can(user, 'edit_others_posts') && can(user, 'publish_posts')

export interface Ability {
  id: 'write' | 'publish' | 'upload' | 'review'
  allowed: boolean
  text: string
}

/**
 * What a writer who cannot upload images should ask for. The NewsDesk plugin
 * adds a News Writer role: a contributor that may also upload images.
 */
export function uploadAdvice(hasCompanion?: boolean): string {
  return hasCompanion
    ? 'You cannot upload images. Ask your site administrator to give your account the News Writer role, which can.'
    : 'You cannot upload images. Ask your site administrator for a role that can, such as News Writer from the NewsDesk Companion plugin.'
}

/** What this account may do on its site, in the user's words. hasCompanion: the site has the NewsDesk plugin. */
export function abilities(user: RemoteUser, { hasCompanion }: { hasCompanion?: boolean } = {}): Ability[] {
  if (!can(user, 'edit_posts'))
    return [
      { id: 'write', allowed: false, text: 'This account cannot write stories. Ask your site administrator for access.' },
    ]
  const upload = can(user, 'upload_files')
  const list: Ability[] = [
    can(user, 'publish_posts')
      ? { id: 'publish', allowed: true, text: 'Publish and schedule your stories' }
      : { id: 'write', allowed: true, text: 'Write stories and submit them for review. An editor publishes them.' },
    {
      id: 'upload',
      allowed: upload,
      text: upload ? 'Upload images' : uploadAdvice(hasCompanion),
    },
  ]
  if (canReview(user)) list.push({ id: 'review', allowed: true, text: "Review and approve other people's stories" })
  return list
}

/**
 * Whether the story's SEO fields reach the site: it has the NewsDesk plugin, and the plugin did not
 * report that the site has no SEO plugin it knows.
 */
export function siteHasSEO(profile: { hasCompanion?: boolean }, meta: Record<string, unknown>): boolean {
  if (!profile.hasCompanion) return false
  const plugin = (meta.seo as { plugin?: unknown } | undefined)?.plugin
  return plugin !== 'none'
}
