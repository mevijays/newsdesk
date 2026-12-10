import { createContext, use } from 'react'
import type { Profile } from '../api/types'

/** The profile open in this tab. It comes from the address, so two tabs can show two sites. */
export const ProfileContext = createContext<Profile | null>(null)

export function useProfile(): Profile {
  const profile = use(ProfileContext)
  if (!profile) throw new Error('useProfile needs an open profile')
  return profile
}
