import type { Profile, Settings } from '../types'
import type { Desk, Flag } from './newsroom'

/** What the milestone 3 mock routes may use. Each package keeps its routes in its own file. */
export interface MockContext {
  desk: (profileId: string) => Desk
  profile: (profileId: string) => Profile
  settings: () => Settings
  flags: Flag[]
  /** False when the mock site is offline. */
  reachable: (profileId: string) => boolean
}

export type MockRoute = [string, RegExp, (id: string, body: any, query: URLSearchParams, id2: string) => unknown]
