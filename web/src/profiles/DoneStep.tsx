import { useState, type FormEvent } from 'react'
import { api, errorText } from '../api/client'
import type { Profile } from '../api/types'
import { siteAddress } from '../lib/text'
import { useApp } from '../state/app'
import { Avatar, Button } from '../ui'
import { CompanionPanel } from '../companion/CompanionPanel'
import { AbilityList } from './AbilityList'
import { ConnectionTest } from './ConnectionTest'
import { StepBody } from './FlowParts'
import { ProfileFields, useProfileDraft } from './ProfileFields'

export function DoneStep({ profile, reconnected }: { profile: Profile; reconnected: boolean }) {
  const { saveProfile, openProfile } = useApp()
  const draft = useProfileDraft(profile)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const name = profile.user.displayName || profile.user.username

  const finish = async (e: FormEvent) => {
    e.preventDefault()
    if (busy || !draft.valid) return
    setBusy(true)
    setError('')
    try {
      if (draft.changed) saveProfile(await api.updateProfile(profile.id, draft.values))
      await openProfile(profile.id)
    } catch (err) {
      setError(errorText(err))
    }
    setBusy(false)
  }

  return (
    <StepBody title={reconnected ? 'You are connected again' : 'You are connected'}>
      <div className="rounded-lg border border-line bg-surface p-5">
        <div className="mb-4 flex items-center gap-3">
          <Avatar name={name} src={profile.user.avatarUrl} size="lg" />
          <p className="min-w-0">
            <span dir="auto" className="block truncate text-lg/8 font-semibold">
              {name}
            </span>
            <span className="block text-soft wrap-anywhere">
              Signed in to {siteAddress(profile.siteUrl)} as {profile.user.username}
            </span>
          </p>
        </div>
        <h2 className="mb-2 font-semibold">What you can do on this site</h2>
        <AbilityList user={profile.user} hasCompanion={profile.hasCompanion} />
        {profile.connection === 'plugin' && (
          <>
            <h2 className="mt-5 mb-2 font-semibold">Connection</h2>
            <ConnectionTest profileId={profile.id} auto />
          </>
        )}
        <h2 className="mt-5 mb-2 font-semibold">NewsDesk plugin on the site</h2>
        <CompanionPanel profile={profile} />
      </div>
      <form onSubmit={finish} noValidate className="space-y-6 pt-2">
        {!reconnected && <ProfileFields draft={draft} />}
        {error && (
          <p role="alert" className="text-danger">
            {error}
          </p>
        )}
        <Button type="submit" variant="primary" busy={busy}>
          Open profile
        </Button>
      </form>
    </StepBody>
  )
}
