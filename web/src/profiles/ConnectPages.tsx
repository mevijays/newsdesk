import { Navigate, useParams } from 'react-router'
import { useApp } from '../state/app'
import { ConnectFlow } from './ConnectFlow'

export const NewProfile = () => <ConnectFlow />

export function Reconnect() {
  const { profileId } = useParams()
  const profile = useApp().profiles.find((p) => p.id === profileId)
  return profile ? <ConnectFlow key={profile.id} reconnect={profile} /> : <Navigate to="/" replace />
}
