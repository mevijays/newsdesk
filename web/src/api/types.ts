// Mirrors internal/core/types.go and contracts/openapi.yaml. Change all three together.

export type Severity = 'error' | 'warning'

export interface Issue {
  code: string
  severity: Severity
  title: string
  detail: string
  fix: string
}

export interface RemoteUser {
  id: number
  username: string
  displayName: string
  avatarUrl: string
  roles: string[]
  capabilities: Record<string, boolean>
}

export interface Profile {
  id: string
  label: string
  color: string
  siteUrl: string
  restUrl: string
  siteName: string
  timezone: string
  gmtOffset: number
  wpVersion: string
  hasCompanion: boolean
  user: RemoteUser
  status: 'connected' | 'needs_reconnect'
  createdAt: string
  lastUsedAt: string | null
  lastSyncAt: string | null
}

export interface SiteCheck {
  ok: boolean
  siteUrl: string
  restUrl: string
  siteName: string
  timezone: string
  gmtOffset: number
  wpVersion: string
  hasCompanion: boolean
  authorizeUrl: string
  autoReturn: boolean
  issues: Issue[]
}

export interface Connection {
  id: string
  state: 'pending' | 'complete' | 'rejected' | 'failed' | 'expired'
  mode: 'auto' | 'manual'
  authorizeUrl: string
  check?: SiteCheck
  profile?: Profile
  issue?: Issue
}

export interface Settings {
  theme: 'system' | 'light' | 'dark'
  missedSchedule: 'ask' | 'publish'
  checkWordPressOrg: boolean
  startAtLogin: boolean
  activeProfileId: string
  aiBaseUrl: string
  aiModel: string
  aiKeySet: boolean
  autosaveHistoryDays: number
}

export interface Bootstrap {
  version: string
  profiles: Profile[]
  settings: Settings
}

export interface ApiErrorBody {
  error: { code: string; message: string; issue?: Issue }
}
