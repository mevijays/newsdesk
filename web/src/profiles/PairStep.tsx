import { useState, type FormEvent } from 'react'
import { api, ApiError, errorText } from '../api/client'
import type { Connection, Issue, SiteCheck } from '../api/types'
import { isWebUrl, siteAddress } from '../lib/text'
import { Button, Field, Icon, Input, IssueCard } from '../ui'
import { StepBody } from './FlowParts'

/** Whether the text is meant as a connection code of the NewsDesk plugin, complete or not. */
export const looksLikeCode = (text: string) => /^\s*newsdesk1\./i.test(text)

const complete = (code: string) => /^newsdesk1\.[\w-]+\.[\w-]+$/.test(code.replace(/\s/g, ''))

interface Props {
  check: SiteCheck
  tabOpened: boolean
  /** Goes with the code: which profile to renew, or how a new one looks. */
  extra: { profileId?: string; color?: string }
  onDone: (conn: Connection) => void
  onCancel: () => void
}

/** Takes the code that the plugin's page in WordPress shows. */
export function PairStep({ check, tabOpened, extra, onDone, onCancel }: Props) {
  const [code, setCode] = useState('')
  const [tried, setTried] = useState(false)
  const [busy, setBusy] = useState(false)
  const [failure, setFailure] = useState<{ issue?: Issue; text: string }>()
  const codeError = complete(code)
    ? ''
    : code.trim()
      ? 'This is not a complete connection code. It starts with “newsdesk1.” Use the Copy button on the NewsDesk page.'
      : 'Paste the connection code from your site.'

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    setTried(true)
    if (busy || codeError) return
    setBusy(true)
    setFailure(undefined)
    try {
      return onDone(await api.pair({ code: code.trim(), url: check.siteUrl, ...extra }))
    } catch (err) {
      setFailure({ issue: err instanceof ApiError ? err.issue : undefined, text: errorText(err) })
    }
    setBusy(false)
  }

  return (
    <StepBody
      title="Paste the connection code from your site"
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
      <ol className="list-decimal space-y-2 ps-6 marker:font-semibold marker:text-accent">
        <li>In the new tab, sign in to {siteAddress(check.siteUrl)} as usual. The NewsDesk page opens.</li>
        <li>Choose “Create a connection code”, then “Copy”.</li>
        <li>Come back here and paste the code below. It works once, for 10 minutes.</li>
      </ol>
      {isWebUrl(check.pairUrl) && (
        <p>
          <a
            href={check.pairUrl}
            target="_blank"
            rel="noopener noreferrer"
            className="font-semibold text-accent underline underline-offset-3"
          >
            Open the NewsDesk page on your site <Icon name="external-link" />
            <span className="sr-only">(new tab)</span>
          </a>
        </p>
      )}
      <form onSubmit={submit} noValidate autoComplete="off" className="space-y-5">
        <Field label="Connection code" error={tried ? codeError : ''}>
          <Input
            value={code}
            onChange={(e) => setCode(e.target.value)}
            placeholder="newsdesk1.…"
            className="font-mono"
            autoCapitalize="none"
            spellCheck={false}
            autoComplete="off"
            data-1p-ignore
            data-lpignore="true"
          />
        </Field>
        {failure && (
          <div role="alert">
            {failure.issue ? <IssueCard issue={failure.issue} /> : <p className="text-danger">{failure.text}</p>}
          </div>
        )}
        <Button type="submit" variant="primary" busy={busy}>
          Finish connecting
        </Button>
      </form>
    </StepBody>
  )
}
