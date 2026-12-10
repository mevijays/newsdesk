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

/** What this account may do on its site, in the user's words. */
export function abilities(user: RemoteUser): Ability[] {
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
      text: upload ? 'Upload images' : 'You cannot upload images. Ask your site administrator if you need to.',
    },
  ]
  if (canReview(user)) list.push({ id: 'review', allowed: true, text: "Review and approve other people's stories" })
  return list
}
