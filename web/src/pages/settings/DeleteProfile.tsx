import { useState, type FormEvent } from 'react'
import { useNavigate } from 'react-router'
import { api, errorText } from '../../api/client'
import type { Profile } from '../../api/types'
import { siteAddress } from '../../lib/text'
import { useApp } from '../../state/app'
import { Button, Dialog, Field, Input, useToast } from '../../ui'

export function DeleteProfile({ profile, onClose }: { profile: Profile; onClose: () => void }) {
  const { dropProfile } = useApp()
  const navigate = useNavigate()
  const toast = useToast()
  const [typed, setTyped] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  // The address rather than the name, so it can be typed on any keyboard.
  const site = siteAddress(profile.siteUrl)
  const confirmed = typed.trim().toLowerCase() === site.toLowerCase()

  const remove = async (e: FormEvent) => {
    e.preventDefault()
    if (busy || !confirmed) return
    setBusy(true)
    try {
      const { revoked } = await api.deleteProfile(profile.id)
      navigate('/')
      dropProfile(profile.id)
      if (revoked) toast({ title: `${profile.label} was deleted` })
      else
        toast({
          tone: 'warn',
          title: `${profile.label} was deleted from this computer`,
          detail: `NewsDesk could not cancel its password on ${site}. On the site, open Users, Profile, Application Passwords and revoke NewsDesk.`,
        })
    } catch (err) {
      setError(errorText(err))
      setBusy(false)
    }
  }

  return (
    <Dialog title={`Delete ${profile.label}?`} onClose={onClose}>
      <form onSubmit={remove} noValidate className="space-y-5">
        <div className="space-y-2">
          <p>
            This removes <strong className="wrap-anywhere">{site}</strong> from this computer. Stories, changes and images you have not
            sent to the site <strong>will be lost</strong>. You cannot undo this.
          </p>
          <p className="text-soft">Stories already on the site stay there.</p>
        </div>
        <Field label={<>Type {site} to confirm</>} error={error}>
          <Input data-autofocus value={typed} onChange={(e) => setTyped(e.target.value)} autoComplete="off" autoCapitalize="none" spellCheck={false} />
        </Field>
        <div className="flex flex-wrap justify-end gap-3">
          <Button onClick={onClose}>Keep profile</Button>
          <Button type="submit" variant="danger" busy={busy} disabled={!confirmed}>
            Delete profile
          </Button>
        </div>
      </form>
    </Dialog>
  )
}
