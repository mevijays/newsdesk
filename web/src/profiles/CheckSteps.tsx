import { useState, type FormEvent } from 'react'
import type { Issue, SiteCheck } from '../api/types'
import { useElapsed } from '../lib/hooks'
import { siteAddress } from '../lib/text'
import { Button, Field, Icon, Input, IssueCard, Spinner } from '../ui'
import { SavePluginButton } from '../companion/CompanionPanel'
import { StepBody } from './FlowParts'
import { looksLikeCode } from './PairStep'

/** Problems of the way without the plugin, which the plugin avoids. */
const pluginHelps = new Set(['rest_blocked', 'app_passwords_disabled', 'auth_header_stripped'])

interface AddressProps {
  url: string
  /** Reconnecting keeps the address. */
  fixed: boolean
  error?: string
  /** Why a pasted connection code did not work. */
  problem?: Issue
  busy?: boolean
  onSubmit: (url: string) => void
  onCancel: () => void
}

export function AddressStep({ url, fixed, error, problem, busy, onSubmit, onCancel }: AddressProps) {
  const [value, setValue] = useState(url)
  const [missing, setMissing] = useState(false)
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (busy) return
    if (value.trim()) onSubmit(value.trim())
    else setMissing(true)
  }
  return (
    <StepBody title={fixed ? 'Reconnect your site' : 'Which site do you write for?'}>
      <form onSubmit={submit} noValidate className="space-y-6">
        <Field
          label="Site address"
          hint={
            fixed
              ? undefined
              : 'The address readers use. If your site’s NewsDesk page gave you a connection code, you can paste that instead.'
          }
          error={missing ? 'Enter the address of your site.' : error}
        >
          <Input
            type="url"
            inputMode="url"
            autoComplete="url"
            spellCheck={false}
            autoFocus
            readOnly={fixed}
            placeholder="example.com"
            value={value}
            onChange={(e) => {
              setValue(e.target.value)
              setMissing(false)
            }}
          />
        </Field>
        {problem && (
          <div role="alert">
            <IssueCard issue={problem} />
          </div>
        )}
        <div className="flex flex-wrap gap-3">
          <Button type="submit" variant="primary" busy={busy}>
            {looksLikeCode(value) ? 'Connect' : 'Check site'}
          </Button>
          <Button variant="ghost" onClick={onCancel}>
            Cancel
          </Button>
        </div>
      </form>
    </StepBody>
  )
}

export function Checking({ url, onStop }: { url: string; onStop: () => void }) {
  const slow = useElapsed(8000)
  return (
    <StepBody title={`Checking ${siteAddress(url)}`} actions={<Button onClick={onStop}>Stop</Button>}>
      <p role="status" className="flex items-center gap-3 text-soft">
        <Spinner className="text-xl text-accent" />
        {slow
          ? 'The site is slow to answer. NewsDesk is still waiting.'
          : 'Looking for WordPress and making sure NewsDesk can connect safely.'}
      </p>
    </StepBody>
  )
}

interface ResultProps {
  check: SiteCheck
  url: string
  /** Why starting the connection failed. */
  problem?: Issue
  busy?: boolean
  onConnect: () => void
  onGetCode: () => void
  onRetry: () => void
  onChangeAddress?: () => void
  onCancel: () => void
}

export function CheckResult({ check, url, problem, busy, onConnect, onGetCode, onRetry, onChangeAddress, onCancel }: ResultProps) {
  const issues = problem ? [problem, ...check.issues.filter((i) => i.code !== problem.code)] : check.issues
  const change = onChangeAddress && <Button onClick={onChangeAddress}>Change address</Button>
  const cancel = (
    <Button variant="ghost" onClick={onCancel}>
      Cancel
    </Button>
  )
  const cards = issues.map((i) => <IssueCard key={i.code} issue={i} />)

  if (!check.ok)
    return (
      <StepBody
        title={`NewsDesk cannot connect to ${siteAddress(check.siteUrl || url)} yet`}
        actions={
          <>
            <Button variant="primary" icon="refresh" onClick={onRetry}>
              Check again
            </Button>
            {change}
            {cancel}
          </>
        }
      >
        {cards}
        {issues.some((i) => pluginHelps.has(i.code)) && (
          <section className="rounded-lg border border-line bg-surface p-5">
            <h2 className="font-semibold">Or connect through the NewsDesk plugin</h2>
            <p className="mt-2 max-w-prose text-soft">
              With this free plugin on the site, NewsDesk does not need what is blocked here. Give the file to your site admin to install
              under Plugins, Add New, Upload Plugin. When it is active, choose “Check again”.
            </p>
            <SavePluginButton />
          </section>
        )}
      </StepBody>
    )

  if (check.pairUrl)
    return (
      <StepBody
        title={`Connect to ${check.siteName || siteAddress(check.siteUrl)}`}
        actions={
          <>
            <Button variant="primary" icon="external-link" onClick={onGetCode}>
              Get a connection code
            </Button>
            {check.authorizeUrl && (
              <Button busy={busy} onClick={onConnect}>
                Connect without the plugin
              </Button>
            )}
            {change}
            {cancel}
          </>
        }
      >
        <p className="text-soft">
          <Icon name="check-circle" className="text-ok" /> {siteAddress(check.siteUrl)} is ready to connect.
        </p>
        {cards}
        <p className="max-w-prose text-lg/7">
          The site has the NewsDesk plugin. Its page opens in a new tab, where you sign in as usual and create a connection code. Paste the
          code here and this computer is connected. You or your site admin can disconnect it there at any time.
        </p>
      </StepBody>
    )

  return (
    <StepBody
      title={`Connect to ${check.siteName || siteAddress(check.siteUrl)}`}
      actions={
        <>
          <Button variant="primary" icon="external-link" busy={busy} onClick={onConnect}>
            {problem ? 'Try again' : 'Connect'}
          </Button>
          {change}
          {cancel}
        </>
      }
    >
      <p className="text-soft">
        <Icon name="check-circle" className="text-ok" /> {siteAddress(check.siteUrl)} is ready to connect.
      </p>
      {cards}
      <p className="max-w-prose text-lg/7">
        Your own site opens in a new tab, where you sign in as usual and approve NewsDesk. Your site then gives NewsDesk its own
        password, which you can cancel at any time, and your real password is never stored.
      </p>
    </StepBody>
  )
}
