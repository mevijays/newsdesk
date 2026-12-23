import { useState } from 'react'
import type { Profile } from '../api/types'
import { siteAddress } from '../lib/text'
import { Button, Icon, useToast } from '../ui'
import { companion } from './api'

/** Saves the plugin zip through the page, so it also works where the service is stood in for. */
async function savePlugin() {
  const res = await fetch(companion.zipUrl, { credentials: 'same-origin' })
  if (!res.ok) throw new Error(String(res.status))
  const url = URL.createObjectURL(await res.blob())
  const a = Object.assign(document.createElement('a'), { href: url, download: 'newsdesk-companion.zip' })
  document.body.append(a)
  a.click()
  a.remove()
  setTimeout(() => URL.revokeObjectURL(url), 10_000)
}

export function SavePluginButton() {
  const toast = useToast()
  const [busy, setBusy] = useState(false)
  const save = async () => {
    setBusy(true)
    try {
      await savePlugin()
    } catch {
      toast({ tone: 'danger', title: 'The plugin file was not saved', detail: 'NewsDesk did not answer. Try again.' })
    }
    setBusy(false)
  }
  return (
    <Button size="sm" icon="download" busy={busy} onClick={save} className="mt-3">
      Save the plugin file
    </Button>
  )
}

/** Whether the site has the NewsDesk plugin, what it adds, and the file for the site admin. */
export function CompanionPanel({ profile }: { profile: Pick<Profile, 'hasCompanion' | 'siteUrl'> }) {
  if (profile.hasCompanion)
    return (
      <p className="flex gap-2 text-soft">
        <Icon name="check" className="mt-1 text-ok" />
        <span>
          {siteAddress(profile.siteUrl)} has the NewsDesk Companion plugin: SEO fields, review notes and “someone is editing this” notices work.
        </span>
      </p>
    )
  return (
    <div className="text-soft">
      <p>
        The free NewsDesk Companion plugin gives NewsDesk a safer way to connect, which also works where a site blocks apps. It adds SEO fields, review notes, “someone is editing this” notices, site updates and a News Writer role that
        can upload images. Everything else works without it.
      </p>
      <p className="mt-2">
        Give the plugin file to your site admin to install under Plugins, Add New, Upload Plugin. Afterwards choose Refresh details in this site’s
        settings.
      </p>
      <SavePluginButton />
    </div>
  )
}
