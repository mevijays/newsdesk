import type { ApiErrorBody, Bootstrap, Connection, ConnectionCheck, Issue, Profile, Settings, SiteCheck } from './types'

/** Added by the client when the local service does not answer at all. */
export const APP_STOPPED = 'app_stopped'

export class ApiError extends Error {
  override name = 'ApiError'
  constructor(
    readonly status: number,
    readonly code: string,
    message: string,
    readonly issue?: Issue,
  ) {
    super(message)
  }
}

const sessionListeners = new Set<() => void>()

/** Calls fn whenever the service answers 401. Returns the unsubscribe function. */
export function onSessionEnded(fn: () => void): () => void {
  sessionListeners.add(fn)
  return () => void sessionListeners.delete(fn)
}

async function toApiError(res: Response): Promise<ApiError> {
  const body = (await res.json().catch(() => null)) as Partial<ApiErrorBody> | null
  const e = body?.error
  return e?.code
    ? new ApiError(res.status, e.code, e.message || 'Something went wrong.', e.issue)
    : new ApiError(res.status, 'internal', 'NewsDesk ran into a problem. Try again.')
}

export interface RequestOptions {
  signal?: AbortSignal
  /** Lets the request finish after the page has closed. Browsers allow this only for bodies up to 64 KiB. */
  keepalive?: boolean
}

/** Shared by every API module; paths start with /api. A Blob is sent as it is, anything else as JSON. */
export async function request<T>(method: string, path: string, body?: unknown, { signal, keepalive }: RequestOptions = {}): Promise<T> {
  const raw = body instanceof Blob
  const headers: Record<string, string> = { Accept: 'application/json' }
  if (method !== 'GET') headers['X-NewsDesk'] = '1'
  if (body !== undefined) headers['Content-Type'] = raw ? 'application/octet-stream' : 'application/json'

  let res: Response
  try {
    res = await fetch(path, {
      method,
      headers,
      signal,
      keepalive,
      credentials: 'same-origin',
      body: raw ? body : body === undefined ? undefined : JSON.stringify(body),
    })
  } catch (cause) {
    if (signal?.aborted) throw cause
    throw new ApiError(0, APP_STOPPED, 'NewsDesk is not answering. Open it again, then retry.')
  }
  if (!res.ok) {
    const err = await toApiError(res)
    if (res.status === 401) sessionListeners.forEach((fn) => fn())
    throw err
  }
  const text = await res.text()
  if (!text) return undefined as T
  try {
    return JSON.parse(text) as T
  } catch {
    throw new ApiError(res.status, 'internal', 'NewsDesk sent an answer this page does not understand.')
  }
}

export type SettingsPatch = Partial<Omit<Settings, 'aiKeySet' | 'activeProfileId'>>
export type ProfilePatch = Partial<Pick<Profile, 'label' | 'color'>>
export interface PairRequest {
  code: string
  url?: string
  color?: string
  profileId?: string
}

export interface ConnectRequest extends ProfilePatch {
  url: string
  profileId?: string
}

/** The address of everything that belongs to a profile. */
export const profilePath = (id: string) => `/api/profiles/${encodeURIComponent(id)}`
const connection = (id: string) => `/api/profiles/connect/${encodeURIComponent(id)}`

export const api = {
  bootstrap: () => request<Bootstrap>('GET', '/api/bootstrap'),

  listProfiles: () => request<{ items: Profile[] | null }>('GET', '/api/profiles').then((r) => r.items ?? []),
  checkSite: (url: string, signal?: AbortSignal) =>
    request<SiteCheck>('POST', '/api/profiles/check', { url }, { signal }),
  updateProfile: (id: string, patch: ProfilePatch) => request<Profile>('PATCH', profilePath(id), patch),
  deleteProfile: (id: string) => request<{ revoked: boolean }>('DELETE', profilePath(id)),
  activateProfile: (id: string) => request<Profile>('POST', `${profilePath(id)}/activate`),
  refreshProfile: (id: string) => request<Profile>('POST', `${profilePath(id)}/refresh`),

  startConnection: (body: ConnectRequest) => request<Connection>('POST', '/api/profiles/connect', body),
  /** Connects with a code from the NewsDesk plugin's page. */
  pair: (body: PairRequest) => request<Connection>('POST', '/api/profiles/pair', body),
  testConnection: (id: string, signal?: AbortSignal) =>
    request<{ checks: ConnectionCheck[] }>('POST', `${profilePath(id)}/test`, undefined, { signal }).then((r) => r.checks),
  getConnection: (id: string) => request<Connection>('GET', connection(id)),
  cancelConnection: (id: string) => request<void>('DELETE', connection(id)),
  finishManually: (id: string, body: { username: string; appPassword: string }) =>
    request<Connection>('POST', `${connection(id)}/manual`, body),

  getSettings: () => request<Settings>('GET', '/api/settings'),
  updateSettings: (patch: SettingsPatch) => request<Settings>('PATCH', '/api/settings', patch),

  quit: () => request<void>('POST', '/api/app/quit'),
}

/** The sentence to show when a call fails. */
export function errorText(err: unknown): string {
  if (err instanceof ApiError) return err.issue?.title || err.message
  return 'Something went wrong. Try again.'
}
