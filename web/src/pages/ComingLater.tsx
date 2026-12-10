import { Navigate } from 'react-router'
import { canReview } from '../lib/abilities'
import { Page } from '../shell/Page'
import { useProfile } from '../state/profile'
import { EmptyState } from '../ui'

const sections = {
  stories: {
    title: 'Stories',
    icon: 'file-text-o',
    text: 'You will write, edit and find your stories here, with or without a connection.',
  },
  review: {
    title: 'Review queue',
    icon: 'check-square-o',
    text: 'You will read stories waiting for approval here, then publish them or send them back with a note.',
  },
  media: {
    title: 'Media',
    icon: 'picture-o',
    text: 'You will keep, crop and caption the images for your stories here.',
  },
  outbox: {
    title: 'Outbox',
    icon: 'paper-plane-o',
    text: 'You will see what is waiting to be sent to your site here, and anything that needs your attention.',
  },
  health: {
    title: 'Site health',
    icon: 'heartbeat',
    text: 'You will see your site’s WordPress, theme and plugin versions here, and which need an update.',
  },
}

/** Placeholder for sections built in later milestones. Replace its route in App.tsx with the real page. */
export function ComingLater({ section }: { section: keyof typeof sections }) {
  const { user } = useProfile()
  if (section === 'review' && !canReview(user)) return <Navigate to="../dashboard" replace />
  const { title, icon, text } = sections[section]
  return (
    <Page title={title}>
      <EmptyState icon={icon} title="Coming in a later version">
        {text}
      </EmptyState>
    </Page>
  )
}
