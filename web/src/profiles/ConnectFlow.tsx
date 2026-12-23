import { useEffect, useEffectEvent, useRef, useState } from 'react'
import { useNavigate } from 'react-router'
import { api, ApiError, errorText } from '../api/client'
import type { Connection, Issue, Profile, SiteCheck } from '../api/types'
import { openApprovalTab } from '../lib/approvalTab'
import { nextColor } from '../lib/colors'
import { FrontPage } from '../shell/FrontPage'
import { useApp } from '../state/app'
import { AddressStep, Checking, CheckResult } from './CheckSteps'
import { DoneStep } from './DoneStep'
import { Steps } from './FlowParts'
import { looksLikeCode, PairStep } from './PairStep'
import { NotConnected, WaitStep } from './WaitStep'

type Step =
  | { name: 'address'; error?: string; problem?: Issue; busy?: boolean }
  | { name: 'checking' }
  | { name: 'result'; check: SiteCheck; problem?: Issue; busy?: boolean }
  | { name: 'waiting'; check: SiteCheck; conn: Connection; tabOpened: boolean }
  | { name: 'code'; check: SiteCheck; tabOpened: boolean }
  | { name: 'not-connected'; check: SiteCheck; conn: Connection }
  | { name: 'done'; profile: Profile }

const stepNumber = (step: Step) => {
  if (step.name === 'done') return 2
  const atAddress = step.name === 'address' || step.name === 'checking' || (step.name === 'result' && !step.check.ok)
  return atAddress ? 0 : 1
}

const asIssue = (err: unknown): Issue =>
  (err instanceof ApiError && err.issue) || { code: 'internal', severity: 'error', title: errorText(err), detail: '', fix: '' }

/** Guides the user from a site address to a working profile. With reconnect, renews an existing one. */
export function ConnectFlow({ reconnect }: { reconnect?: Profile }) {
  const { profiles, saveProfile } = useApp()
  const navigate = useNavigate()
  const [url, setUrl] = useState(reconnect?.siteUrl ?? '')
  const [step, setStep] = useState<Step>(reconnect ? { name: 'checking' } : { name: 'address' })
  const checkCall = useRef<AbortController>(null)

  const check = async (address: string) => {
    checkCall.current?.abort()
    const call = (checkCall.current = new AbortController())
    setStep({ name: 'checking' })
    try {
      const result = await api.checkSite(address, call.signal)
      if (!call.signal.aborted) setStep({ name: 'result', check: { ...result, issues: result.issues ?? [] } })
    } catch (err) {
      if (!call.signal.aborted) setStep({ name: 'address', error: errorText(err) })
    }
  }

  const start = useEffectEvent(() => {
    if (reconnect) void check(reconnect.siteUrl)
  })
  useEffect(() => {
    start()
    return () => checkCall.current?.abort()
  }, [])

  const connect = async (site: SiteCheck) => {
    const tab = openApprovalTab()
    setStep({ name: 'result', check: site, busy: true })
    try {
      const conn = await api.startConnection(
        reconnect
          ? { url: reconnect.siteUrl, profileId: reconnect.id }
          : { url: site.siteUrl || url, color: nextColor(profiles.map((p) => p.color)) },
      )
      tab.go(conn.authorizeUrl)
      setStep({ name: 'waiting', check: site, conn, tabOpened: tab.opened })
    } catch (err) {
      tab.close()
      setStep({ name: 'result', check: site, problem: asIssue(err) })
    }
  }

  /** The site has the NewsDesk plugin: its page gives a code to paste here. */
  const getCode = (site: SiteCheck) => {
    const tab = openApprovalTab()
    tab.go(site.pairUrl)
    setStep({ name: 'code', check: site, tabOpened: tab.opened })
  }

  const look = () => (reconnect ? { profileId: reconnect.id } : { color: nextColor(profiles.map((p) => p.color)) })

  const paired = (conn: Connection) => {
    if (!conn.profile) return
    saveProfile(conn.profile)
    setStep({ name: 'done', profile: conn.profile })
  }

  /** A code instead of an address: it says itself which site it is for. */
  const pairNow = async (code: string) => {
    setStep({ name: 'address', busy: true })
    try {
      paired(await api.pair({ code, ...look() }))
    } catch (err) {
      setStep({ name: 'address', problem: asIssue(err) })
    }
  }

  const settled = (site: SiteCheck, conn: Connection) => {
    if (conn.state === 'complete' && conn.profile) {
      saveProfile(conn.profile)
      setStep({ name: 'done', profile: conn.profile })
    } else setStep({ name: 'not-connected', check: site, conn })
  }

  const leave = () => navigate(reconnect ? `/p/${reconnect.id}/settings` : '/')
  const changeAddress = reconnect ? undefined : () => setStep({ name: 'address' })

  const body = () => {
    switch (step.name) {
      case 'address':
        return (
          <AddressStep
            url={url}
            fixed={!!reconnect}
            error={step.error}
            problem={step.problem}
            busy={step.busy}
            onSubmit={(address) => {
              if (looksLikeCode(address)) return void pairNow(address)
              setUrl(address)
              void check(address)
            }}
            onCancel={leave}
          />
        )
      case 'checking':
        return (
          <Checking
            url={url}
            onStop={() => {
              checkCall.current?.abort()
              if (reconnect) leave()
              else setStep({ name: 'address' })
            }}
          />
        )
      case 'result':
        return (
          <CheckResult
            check={step.check}
            url={url}
            problem={step.problem}
            busy={step.busy}
            onConnect={() => connect(step.check)}
            onGetCode={() => getCode(step.check)}
            onRetry={() => check(url)}
            onChangeAddress={changeAddress}
            onCancel={leave}
          />
        )
      case 'code':
        return (
          <PairStep
            check={step.check}
            tabOpened={step.tabOpened}
            extra={look()}
            onDone={paired}
            onCancel={() => setStep({ name: 'result', check: step.check })}
          />
        )
      case 'waiting':
        return (
          <WaitStep
            key={step.conn.id}
            conn={step.conn}
            tabOpened={step.tabOpened}
            username={reconnect?.user.username}
            onSettled={(conn) => settled(step.check, conn)}
            onCancel={() => {
              api.cancelConnection(step.conn.id).catch(() => {}) // it expires by itself
              setStep({ name: 'result', check: step.check })
            }}
          />
        )
      case 'not-connected':
        return (
          <NotConnected
            conn={step.conn}
            onRetry={() => setStep({ name: 'result', check: step.check })}
            onCancel={leave}
          />
        )
      case 'done':
        return <DoneStep profile={step.profile} reconnected={!!reconnect} />
    }
  }

  return (
    <FrontPage narrow>
      <Steps current={stepNumber(step)} />
      {body()}
    </FrontPage>
  )
}
