import type { Issue } from '../api/types'

export type IssueAction = 'publishNow' | 'newTime' | 'compare' | 'duplicate' | 'trash' | 'retry' | 'review' | 'images'

/** What the writer can do about a problem with a story, the most likely first. */
export function issueActions(issue: Issue): IssueAction[] {
  switch (issue.code) {
    case 'missed_schedule':
      return ['publishNow', 'newTime']
    case 'not_published':
      return ['publishNow', 'retry']
    case 'conflict':
      return ['compare']
    case 'remote_gone':
      return ['duplicate', 'trash']
    case 'media_missing':
      return ['images', 'retry']
    case 'no_publish_capability':
      return ['review']
    case 'no_edit_capability':
      // A warning: the desk published or scheduled the story, and the account may
      // no longer edit it. Trying again cannot change that.
      return issue.severity === 'warning' ? [] : ['retry']
    default:
      return ['retry']
  }
}

export const actionLabels: Record<IssueAction, string> = {
  publishNow: 'Publish now',
  newTime: 'Choose a new time',
  compare: 'Compare versions',
  duplicate: 'Keep as a new draft',
  trash: 'Move to trash',
  retry: 'Try again',
  review: 'Submit for review instead',
  images: 'Open the image library',
}
