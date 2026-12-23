import { useEffect, useEffectEvent, useRef, useState } from 'react'
import { api, errorText } from '../api/client'
import type { ConnectionCheck } from '../api/types'
import { Button, Icon, IssueCard, Spinner } from '../ui'

const names: Record<ConnectionCheck['id'], string> = {
  read: 'Reading from the site',
  story: 'Sending stories, with links, videos and Hindi text',
  image: 'Sending pictures',
}

/** Tries what NewsDesk needs from a connection through the plugin. Nothing is saved on the site. */
export function ConnectionTest({ profileId, auto = false }: { profileId: string; auto?: boolean }) {
  const [busy, setBusy] = useState(auto)
  const [checks, setChecks] = useState<ConnectionCheck[]>()
  const [error, setError] = useState('')
  const call = useRef<AbortController>(null)

  const run = async () => {
    call.current?.abort()
    const mine = (call.current = new AbortController())
    setBusy(true)
    setError('')
    try {
      const result = await api.testConnection(profileId, mine.signal)
      if (mine.signal.aborted) return
      setChecks(result)
    } catch (err) {
      if (mine.signal.aborted) return
      setChecks(undefined)
      setError(errorText(err))
    }
    setBusy(false)
  }

  const start = useEffectEvent(() => {
    if (auto) void run()
  })
  useEffect(() => {
    start()
    return () => call.current?.abort()
  }, [])

  const works = checks?.every((c) => c.ok)
  return (
    <div className="space-y-3">
      <div role="status">
        {busy ? (
          <p className="flex items-center gap-3 text-soft">
            <Spinner className="text-accent" /> Testing the connection
          </p>
        ) : (
          checks && (
            <>
              <p className="font-semibold">
                {works ? 'The connection works.' : 'Connected, but something on the site’s side blocks part of it.'}
              </p>
              <ul className="mt-2 space-y-1">
                {checks.map((c) => (
                  <li key={c.id} className="flex gap-2">
                    <Icon name={c.ok ? 'check' : 'times'} className={c.ok ? 'mt-1 text-ok' : 'mt-1 text-danger'} />
                    <span>
                      {names[c.id] ?? c.id}
                      <span className="sr-only">{c.ok ? ': works' : ': does not work'}</span>
                    </span>
                  </li>
                ))}
              </ul>
            </>
          )
        )}
      </div>
      {!busy && checks?.map((c) => c.issue && <IssueCard key={c.id} issue={c.issue} />)}
      {error && (
        <p role="alert" className="text-danger">
          {error}
        </p>
      )}
      {!busy && (!auto || !works) && (
        <Button size="sm" onClick={run}>
          {checks || error ? 'Test again' : 'Test site connection'}
        </Button>
      )}
    </div>
  )
}
