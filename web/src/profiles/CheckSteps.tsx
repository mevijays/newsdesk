import { useState, type FormEvent } from 'react'
import type { Issue, SiteCheck } from '../api/types'
import { useElapsed } from '../lib/hooks'
import { siteAddress } from '../lib/text'
import { Button, Field, Icon, Input, IssueCard, Spinner } from '../ui'
import { StepBody } from './FlowParts'

interface AddressProps {
  url: string
  /** Reconnecting keeps the address. */
  fixed: boolean
  error?: string
  onSubmit: (url: string) => void
  onCancel: () => void
}

export function AddressStep({ url, fixed, error, onSubmit, onCancel }: AddressProps) {
  const [value, setValue] = useState(url)
  const [missing, setMissing] = useState(false)
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (value.trim()) onSubmit(value.trim())
    else setMissing(true)
  }
  return (
    <StepBody title={fixed ? 'Reconnect your site' : 'Which site do you write for?'}>
      <form onSubmit={submit} noValidate className="space-y-6">
        <Field
          label="Site address"
          hint="The address readers use. NewsDesk works with WordPress sites."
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
        <div className="flex flex-wrap gap-3">
          <Button type="submit" variant="primary">
            Check site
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
  onRetry: () => void
  onChangeAddress?: () => void
  onCancel: () => void
}

export function CheckResult({ check, url, problem, busy, onConnect, onRetry, onChangeAddress, onCancel }: ResultProps) {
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
