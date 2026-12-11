import { useState } from 'react'
import { Link } from 'react-router'
import { errorText } from '../api/client'
import { useOnline } from '../lib/hooks'
import { siteAddress, whenUsed } from '../lib/text'
import { useProfile } from '../state/profile'
import { useSync } from '../state/sync'
import { Button, Dialog, IconButton, IssueCard, StatusDot, useToast } from '../ui'

/** Whether the site answers and work is being sent, in the top bar. Opens the details. */
export function SyncIndicator() {
  const profile = useProfile()
  const online = useOnline()
  const { status, stopped, syncNow } = useSync()
  const [open, setOpen] = useState(false)
  const [busy, setBusy] = useState(false)
  const toast = useToast()

  const [tone, text] = stopped
    ? (['danger', 'NewsDesk is not answering'] as const)
    : !online
      ? (['warn', 'Offline'] as const)
      : status && !status.online
        ? (['warn', 'Site not answering'] as const)
        : status?.syncing
          ? (['ok', 'Sending'] as const)
          : (['ok', 'Online'] as const)

  const sync = async () => {
    setBusy(true)
    try {
      await syncNow()
    } catch (err) {
      toast({ tone: 'danger', title: 'Could not start the sync', detail: errorText(err) })
    }
    setBusy(false)
  }

  return (
    <div className="flex min-w-0 items-center gap-1">
      <button
        type="button"
        onClick={() => setOpen(true)}
        aria-haspopup="dialog"
        className="flex min-h-10 min-w-0 items-center gap-2 rounded-md px-2 hover:bg-sunken"
      >
        <span role="status">
          <StatusDot tone={tone}>{text}</StatusDot>
        </span>
        {status?.lastSyncAt && <span className="truncate text-sm text-faint max-md:hidden">Checked {whenUsed(status.lastSyncAt)}</span>}
      </button>
      <IconButton
        icon="refresh"
        label="Sync now"
        onClick={sync}
        disabled={busy || stopped}
        className={busy || status?.syncing ? '[&_i]:animate-spin' : undefined}
      />
      {open && (
        <Dialog title="Sync" onClose={() => setOpen(false)} footer={<Button variant="primary" icon="refresh" busy={busy} onClick={sync}>Sync now</Button>}>
          <div className="space-y-4">
            {stopped && (
              <p>NewsDesk is not answering on this computer. Your open stories are kept in this browser. Open NewsDesk again from your applications.</p>
            )}
            {status?.issue && <IssueCard issue={status.issue} />}
            <dl className="grid grid-cols-[auto_1fr] gap-x-6 gap-y-1.5">
              <dt className="text-faint">Site</dt>
              <dd className="wrap-anywhere">{siteAddress(profile.siteUrl)}</dd>
              <dt className="text-faint">Last checked</dt>
              <dd>{status?.lastSyncAt ? whenUsed(status.lastSyncAt) : 'Not yet'}</dd>
              <dt className="text-faint">Waiting to be sent</dt>
              <dd>
                <Link to={`/p/${profile.id}/outbox`} onClick={() => setOpen(false)} className="text-accent underline underline-offset-3">
                  {status?.queued ?? 0} {status?.queued === 1 ? 'story' : 'stories'}
                </Link>
              </dd>
              <dt className="text-faint">Need you</dt>
              <dd>
                <Link to={`/p/${profile.id}/stories?tab=attention`} onClick={() => setOpen(false)} className="text-accent underline underline-offset-3">
                  {status?.attention ?? 0} {status?.attention === 1 ? 'story' : 'stories'}
                </Link>
              </dd>
            </dl>
            <p className="text-sm text-faint">NewsDesk checks the site every few seconds while this page is open. You can keep writing offline.</p>
          </div>
        </Dialog>
      )}
    </div>
  )
}
