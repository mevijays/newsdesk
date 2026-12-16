import { useState } from 'react'
import { errorText } from '../../api/client'
import { whenUsed } from '../../lib/text'
import { useApp } from '../../state/app'
import { releaseLabel, releasePage, useUpdates } from '../../state/updates'
import { Button, Icon, Switch } from '../../ui'

/** The update check, in the "This computer" card. Hidden in builds without it. */
export function UpdateSettings() {
  const { settings, changeSettings } = useApp()
  const { view, check } = useUpdates()
  const [busy, setBusy] = useState(false)
  const [problem, setProblem] = useState('')
  const [checked, setChecked] = useState(false)
  if (view.kind !== 'ready') return null
  const { status } = view
  const url = releasePage(status)

  const checkNow = async () => {
    setBusy(true)
    setProblem('')
    try {
      await check()
      setChecked(true)
    } catch (err) {
      setProblem(errorText(err))
    }
    setBusy(false)
  }

  return (
    <div className="space-y-3">
      <Switch
        label="Check for new versions of NewsDesk"
        hint="Once a day NewsDesk asks GitHub whether a newer version exists. GitHub sees this computer’s internet address and the NewsDesk version, nothing about you, your sites or your stories. NewsDesk never downloads or installs anything by itself."
        checked={settings.checkUpdates}
        onChange={(checkUpdates) => {
          setChecked(false)
          setProblem('')
          void changeSettings({ checkUpdates })
        }}
      />
      {settings.checkUpdates && (
        <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
          <Button size="sm" icon="refresh" busy={busy} onClick={checkNow}>
            Check now
          </Button>
          <p aria-live="polite" className="text-sm text-soft">
            {problem ? (
              problem
            ) : status.latest && url ? (
              <>
                NewsDesk {releaseLabel(status)} is ready.{' '}
                <a href={url} target="_blank" rel="noopener noreferrer" className="text-accent underline underline-offset-3">
                  Download from GitHub <Icon name="external-link" />
                  <span className="sr-only"> (opens in a new tab)</span>
                </a>
              </>
            ) : checked ? (
              'You have the newest version.'
            ) : status.checkedAt ? (
              `Last checked ${whenUsed(status.checkedAt)}.`
            ) : (
              'Not checked yet.'
            )}
          </p>
        </div>
      )}
    </div>
  )
}
