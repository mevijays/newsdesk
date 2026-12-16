import type { UpdateStatus } from '../types'
import type { MockContext, MockRoute } from './m3'
import { Refused } from './newsroom'
import * as R from './rules'

// Milestone 5 mock routes: the notice of a newer NewsDesk release. With the "update" flag a newer
// release exists; with "noupdates" the routes answer 404, as in a build without the update check.

const RELEASE = { latest: '1.4.0', name: 'NewsDesk 1.4', url: 'https://github.com/mevijays/newsdesk/releases/tag/v1.4.0' }

/** As the service's version comparison, for release versions only. */
const newer = (a: string, b: string) => {
  const parts = (v: string) => v.replace(/^v/i, '').split('.').map(Number)
  const [x, y] = [parts(a), parts(b)]
  for (let i = 0; i < 3; i++) if ((x[i] ?? 0) !== (y[i] ?? 0)) return (x[i] ?? 0) > (y[i] ?? 0)
  return false
}

export function updateRoutes(m: MockContext, current: string): MockRoute[] {
  const published = new Date(Date.now() - 3 * 86_400_000).toISOString()
  let checkedAt = new Date(Date.now() - 2 * 3_600_000).toISOString()
  let lastCheck = 0
  let dismissed = ''

  const status = (): UpdateStatus => {
    const enabled = m.settings().checkUpdates
    const out: UpdateStatus = { enabled, current, checkedAt, dismissed: false }
    if (!enabled || !m.flags.includes('update')) return out
    return { ...out, ...RELEASE, publishedAt: published, dismissed: !!dismissed && !newer(RELEASE.latest, dismissed) }
  }
  const available = () => {
    if (m.flags.includes('noupdates')) throw new Refused(404, 'not_found', 'This item no longer exists.')
  }

  return [
    ['GET', /^updates$/, () => (available(), status())],
    [
      'POST',
      /^updates\/check$/,
      () => {
        available()
        if (!m.settings().checkUpdates) throw R.updateRefusals.off()
        if (Date.now() - lastCheck < R.CHECK_GAP_MS) throw R.updateRefusals.tooSoon()
        lastCheck = Date.now()
        if (m.flags.includes('offline')) throw R.updateRefusals.offline()
        checkedAt = new Date().toISOString()
        return status()
      },
    ],
    [
      'POST',
      /^updates\/dismiss$/,
      (_, b) => {
        available()
        const v = R.updateVersion(b).replace(/^v/i, '')
        if (!dismissed || newer(v, dismissed)) dismissed = v
        return status()
      },
    ],
  ]
}
