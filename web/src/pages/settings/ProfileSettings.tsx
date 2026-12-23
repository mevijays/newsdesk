import { useState, type FormEvent } from 'react'
import { Link } from 'react-router'
import { api, errorText } from '../../api/client'
import { CompanionPanel } from '../../companion/CompanionPanel'
import { siteAddress } from '../../lib/text'
import { AbilityList } from '../../profiles/AbilityList'
import { ConnectionTest } from '../../profiles/ConnectionTest'
import { ProfileFields, useProfileDraft } from '../../profiles/ProfileFields'
import { useApp } from '../../state/app'
import { useProfile } from '../../state/profile'
import { Button, buttonClass, Card, useToast } from '../../ui'
import { DeleteProfile } from './DeleteProfile'

export function ProfileSettings() {
  const profile = useProfile()
  // The key starts a fresh form when the profile switcher changes the profile.
  return (
    <>
      <EditProfile key={profile.id} />
      <Account />
      <Card title="NewsDesk plugin">
        <CompanionPanel profile={profile} />
      </Card>
    </>
  )
}

function EditProfile() {
  const profile = useProfile()
  const { saveProfile } = useApp()
  const toast = useToast()
  const draft = useProfileDraft(profile)
  const [busy, setBusy] = useState(false)
  const save = async (e: FormEvent) => {
    e.preventDefault()
    if (busy || !draft.valid) return
    setBusy(true)
    try {
      const saved = await api.updateProfile(profile.id, draft.values)
      saveProfile(saved)
      draft.setLabel(saved.label)
      toast({ title: 'Profile saved' })
    } catch (err) {
      toast({ tone: 'danger', title: 'The profile was not saved', detail: errorText(err) })
    }
    setBusy(false)
  }
  return (
    <Card title="Profile">
      <form onSubmit={save} noValidate className="space-y-6">
        <ProfileFields draft={draft} />
        <Button type="submit" variant="primary" busy={busy} disabled={!draft.changed || !draft.valid}>
          Save profile
        </Button>
      </form>
    </Card>
  )
}

function Account() {
  const profile = useProfile()
  const { refreshProfile } = useApp()
  const toast = useToast()
  const [busy, setBusy] = useState(false)
  const [deleting, setDeleting] = useState(false)
  const site = siteAddress(profile.siteUrl)

  const refresh = async () => {
    setBusy(true)
    const err = await refreshProfile(profile.id)
    setBusy(false)
    if (!err) toast({ title: 'Account details are up to date' })
    else if (err.code === 'offline')
      toast({ tone: 'warn', title: `${site} is not answering`, detail: 'Nothing changed. Try again when you are online.' })
    else toast({ tone: 'danger', title: errorText(err), detail: err.issue?.fix })
  }

  return (
    <Card title="Account and connection">
      <p className="mb-3 wrap-anywhere">
        Signed in to <strong>{site}</strong> as <strong>{profile.user.username}</strong>.
      </p>
      <AbilityList user={profile.user} />
      <div className="mt-5">
        {profile.connection === 'plugin' ? (
          <>
            <p className="mb-3">Connected through the NewsDesk plugin on the site.</p>
            <ConnectionTest key={profile.id} profileId={profile.id} />
          </>
        ) : (
          <p>
            Connected with a password that WordPress made for NewsDesk.
            {profile.hasCompanion && ' The site has the NewsDesk plugin: reconnect to use its safer connection.'}
          </p>
        )}
      </div>
      <div className="mt-5 flex flex-wrap gap-3">
        <Button icon="refresh" busy={busy} onClick={refresh}>
          Refresh details
        </Button>
        <Link to={`/reconnect/${profile.id}`} className={buttonClass()}>
          Reconnect
        </Link>
      </div>
      <p className="mt-3 text-sm text-faint">
        Refresh after your access on the site changes. Reconnect if the site stops accepting NewsDesk.
      </p>
      <div className="mt-6 flex flex-wrap items-center justify-between gap-4 border-t border-line pt-5">
        <p className="text-soft">Remove this site and its local work from this computer.</p>
        <Button className="text-danger" icon="trash-o" onClick={() => setDeleting(true)}>
          Delete profile
        </Button>
      </div>
      {deleting && <DeleteProfile profile={profile} onClose={() => setDeleting(false)} />}
    </Card>
  )
}
