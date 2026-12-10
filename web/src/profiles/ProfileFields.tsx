import { useState } from 'react'
import type { Profile } from '../api/types'
import { PROFILE_COLORS, safeColor } from '../lib/colors'
import { ColorPicker, Field, Input } from '../ui'

export function useProfileDraft(profile: Profile) {
  const [label, setLabel] = useState(profile.label)
  const [color, setColor] = useState(safeColor(profile.color))
  const values = { label: label.trim(), color }
  return {
    label,
    setLabel,
    color,
    setColor,
    values,
    valid: values.label !== '',
    changed: values.label !== profile.label || color !== profile.color,
  }
}

export const ProfileFields = ({ draft }: { draft: ReturnType<typeof useProfileDraft> }) => (
  <>
    <Field label="Profile name" hint="Only you see this." error={draft.valid ? '' : 'Enter a name for this profile.'}>
      <Input value={draft.label} maxLength={80} onChange={(e) => draft.setLabel(e.target.value)} />
    </Field>
    <ColorPicker legend="Colour" colors={PROFILE_COLORS} value={draft.color} onChange={draft.setColor} />
  </>
)
