import { useEffect, useEffectEvent, useState, type FormEvent } from 'react'
import { api, ApiError, errorText } from '../api/client'
import type { Connection, Issue } from '../api/types'
import { cx } from '../lib/cx'
import { isWebUrl } from '../lib/text'
import { Button, Field, Icon, Input, IssueCard, Spinner } from '../ui'
import { StepBody } from './FlowParts'

const POLL_MS = 1000

/** Calls onSettled once the connection is no longer pending. */
function usePoll(conn: Connection, onSettled: (conn: Connection) => void) {
  const settled = useEffectEvent(onSettled)
  const gone = useEffectEvent(() => onSettled({ ...conn, state: 'expired' }))
  useEffect(() => {
    let stopped = false
    let asking = false
    let timer = setTimeout(ask, POLL_MS)
    async function ask() {
      if (asking || stopped) return
      asking = true
      clearTimeout(timer)
      try {
        const next = await api.getConnection(conn.id)
        if (!stopped && next.state !== 'pending') return settled(next)
      } catch (err) {
        // The service was restarted and forgot it. Any other failure may pass, so keep asking.
        if (!stopped && err instanceof ApiError && err.code === 'not_found') return gone()
      } finally {
        asking = false
      }
      if (!stopped) timer = setTimeout(ask, POLL_MS)
    }
    // Browsers slow timers down in hidden tabs, so ask as soon as the user comes back.
    const visible = () => !document.hidden && void ask()
    document.addEventListener('visibilitychange', visible)
    return () => {
      stopped = true
      clearTimeout(timer)
      document.removeEventListener('visibilitychange', visible)
    }
  }, [conn.id])
}

interface Props {
  conn: Connection
  tabOpened: boolean
  username?: string
  onSettled: (conn: Connection) => void
  onCancel: () => void
}

export function WaitStep({ conn, tabOpened, username, onSettled, onCancel }: Props) {
  usePoll(conn, onSettled)
  const manual = conn.mode === 'manual'
  const approvalLink = (href: string, text: string) =>
    isWebUrl(href) && (
      <a href={href} target="_blank" rel="noopener noreferrer" className="font-semibold text-accent underline underline-offset-3">
        {text} <Icon name="external-link" />
        <span className="sr-only">(new tab)</span>
      </a>
    )
  const link = approvalLink(conn.authorizeUrl, 'Open the approval page')
  const form = <ManualForm conn={conn} username={username} onSettled={onSettled} />
  return (
    <StepBody
      title={manual ? 'Approve NewsDesk, then paste the password' : 'Approve NewsDesk on your site'}
      actions={
        <Button variant="ghost" onClick={onCancel}>
          Cancel
        </Button>
      }
    >
      {!tabOpened && (
        <p role="alert" className="rounded-lg bg-warn-wash p-4">
          <Icon name="exclamation-triangle" className="text-warn" /> Your browser blocked the new tab. Use the link below.
        </p>
      )}
      {manual ? (
        <>
          {conn.returnBlocked && (
            <p className="max-w-prose rounded-lg bg-accent-wash p-4">
              <Icon name="info-circle" className="text-accent" /> Your site’s security settings do not let the approval page return to
              NewsDesk by itself, so this takes one more step: you copy the password your site shows.
            </p>
          )}
          <ol className="list-decimal space-y-2 ps-6 marker:font-semibold marker:text-accent">
            <li>In the new tab, sign in to your site as usual.</li>
            <li>Choose “Yes, I approve of this connection”.</li>
            <li>Your site shows a new password made for NewsDesk. Copy it.</li>
            <li>Come back here and paste it below.</li>
          </ol>
          <p>{link}</p>
          {form}
        </>
      ) : (
        <>
          <p className="max-w-prose">
            In the new tab, sign in to your site and choose “Yes, I approve of this connection”. This page continues by itself.
          </p>
          <p role="status" className="flex items-center gap-3 text-soft">
            <Spinner className="text-xl text-accent" /> Waiting for your approval
          </p>
          <p>{link}</p>
          <details className="rounded-lg border border-line p-4">
            <summary className="cursor-pointer font-semibold">Did your site show an error or a password instead?</summary>
            <div className="mt-4 space-y-4">
              <p className="max-w-prose">
                Some sites’ security settings block the approval page when it is set to return to NewsDesk. If you see an error such as
                “403 Forbidden”, {approvalLink(conn.manualUrl, 'open the approval page without the return')}, approve NewsDesk, then
                paste the password your site shows.
              </p>
              {form}
            </div>
          </details>
        </>
      )}
    </StepBody>
  )
}

function ManualForm({ conn, username = '', onSettled }: Pick<Props, 'conn' | 'username' | 'onSettled'>) {
  const [name, setName] = useState(username)
  const [password, setPassword] = useState('')
  const [shown, setShown] = useState(false)
  const [tried, setTried] = useState(false)
  const [busy, setBusy] = useState(false)
  const [failure, setFailure] = useState<{ issue?: Issue; text: string }>()

  const nameError = name.trim() ? '' : 'Enter the username you use on your site.'
  // WordPress always makes 24 letters and digits. Checking here keeps a real password from being sent by mistake.
  const passwordError = /^[a-z0-9]{24}$/i.test(password.replace(/\s/g, ''))
    ? ''
    : password.trim()
      ? 'This is not the password your site made for NewsDesk. That one has 24 letters and numbers. Do not use your normal password.'
      : 'Paste the password your site showed.'

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    setTried(true)
    if (busy || nameError || passwordError) return
    setBusy(true)
    setFailure(undefined)
    try {
      const next = await api.finishManually(conn.id, { username: name.trim(), appPassword: password })
      if (next.state !== 'pending') return onSettled(next)
    } catch (err) {
      setFailure({ issue: err instanceof ApiError ? err.issue : undefined, text: errorText(err) })
    }
    setBusy(false)
  }

  return (
    <form onSubmit={submit} noValidate autoComplete="off" className="space-y-5">
      <Field label="Username" hint="The name you sign in with on your site." error={tried ? nameError : ''}>
        <Input value={name} onChange={(e) => setName(e.target.value)} autoCapitalize="none" spellCheck={false} autoComplete="off" />
      </Field>
      <Field label="Password made for NewsDesk" hint="Spaces do not matter." error={tried ? passwordError : ''}>
        {/* Masked with CSS, not type="password": browsers would offer to keep the site's password themselves. */}
        <Input
          value={password}
          onChange={(e) => setPassword(e.target.value)}
          placeholder="xxxx xxxx xxxx xxxx xxxx xxxx"
          className={cx('font-mono', !shown && password && '[-webkit-text-security:disc] [text-security:disc]')}
          autoCapitalize="none"
          spellCheck={false}
          autoComplete="off"
          data-1p-ignore
          data-lpignore="true"
        />
      </Field>
      <Button type="button" variant="ghost" size="sm" aria-pressed={shown} onClick={() => setShown((v) => !v)}>
        <Icon name={shown ? 'eye-slash' : 'eye'} /> {shown ? 'Hide password' : 'Show password'}
      </Button>
      {failure && (
        <div role="alert">
          {failure.issue ? <IssueCard issue={failure.issue} /> : <p className="text-danger">{failure.text}</p>}
        </div>
      )}
      <Button type="submit" variant="primary" busy={busy}>
        Finish connecting
      </Button>
    </form>
  )
}

const endings = {
  rejected: {
    title: 'The connection was not approved',
    text: 'Your site reported that the request was declined. Nothing was saved. If that was a mistake, try again and choose “Yes, I approve of this connection”.',
  },
  expired: {
    title: 'The request ran out of time',
    text: 'For safety, each request lasts 15 minutes. Start a new one when you are ready.',
  },
  failed: { title: 'The connection did not work', text: 'Nothing was saved. Try again.' },
}

export function NotConnected({ conn, onRetry, onCancel }: { conn: Connection; onRetry: () => void; onCancel: () => void }) {
  const ending = endings[conn.state as keyof typeof endings] ?? endings.failed
  return (
    <StepBody
      title={ending.title}
      actions={
        <>
          <Button variant="primary" onClick={onRetry}>
            Try again
          </Button>
          <Button variant="ghost" onClick={onCancel}>
            Cancel
          </Button>
        </>
      }
    >
      {conn.issue ? <IssueCard issue={conn.issue} /> : <p className="max-w-prose text-lg/7 text-soft">{ending.text}</p>}
    </StepBody>
  )
}
