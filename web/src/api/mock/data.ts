import type { Issue, Profile, RemoteUser, Settings, SiteCheck } from '../types'

const caps = (...names: string[]) => Object.fromEntries(['read', ...names].map((n) => [n, true]))

export const writerCaps = caps('edit_posts', 'delete_posts')
export const authorCaps = caps('edit_posts', 'publish_posts', 'upload_files', 'edit_published_posts', 'delete_posts', 'delete_published_posts')
export const editorCaps = caps(
  'edit_posts', 'publish_posts', 'upload_files', 'edit_published_posts', 'delete_posts', 'delete_published_posts',
  'edit_others_posts', 'delete_others_posts', 'edit_private_posts', 'moderate_comments', 'manage_categories',
)

const issue = (code: string, severity: Issue['severity'], title: string, detail: string, fix: string): Issue => ({
  code,
  severity,
  title,
  detail,
  fix,
})

export const issues = {
  appPasswordsOff: issue(
    'app_passwords_disabled',
    'error',
    'This site does not let apps connect',
    'WordPress can give each app its own password, but that feature is turned off on this site. A security plugin often does this.',
    'Ask your site administrator to allow application passwords. In Wordfence, the setting is under All Options, "Disable WordPress application passwords".',
  ),
  unreachable: issue(
    'unreachable',
    'error',
    'The site did not answer',
    'NewsDesk could not reach this address.',
    'Check the spelling and your internet connection, then check again.',
  ),
  insecure: issue(
    'insecure_http',
    'error',
    'The site has no secure connection',
    'Without https, other people on the network could read your password.',
    'Ask your host to turn on a free HTTPS certificate.',
  ),
  oldWordPress: issue(
    'wordpress_too_old',
    'warning',
    'This site runs an old version of WordPress',
    'WordPress 5.8 works with NewsDesk, but it no longer gets every security fix.',
    'Ask your site administrator to update WordPress.',
  ),
  noUpload: issue(
    'no_upload_capability',
    'warning',
    'Some accounts on this site cannot upload images',
    'You can still write stories and submit them for review.',
    'Ask your site administrator if you need to add images.',
  ),
  restBlocked: issue(
    'rest_blocked',
    'error',
    'The site blocks apps like NewsDesk',
    'A firewall or security plugin does not let apps talk to WordPress on this site.',
    'Ask your site administrator to allow the WordPress REST API for signed-in users.',
  ),
  badCode: issue(
    'bad_code',
    'error',
    'This connection code does not work',
    'A code works once and only for 10 minutes. This one is incomplete, was already used or is too old.',
    'Create a new code on the NewsDesk page in WordPress, use its Copy button and paste it here.',
  ),
  differentSite: issue(
    'different_site',
    'error',
    'This code is for a different site',
    'The code belongs to another site.',
    'Create the code on the site you want to connect.',
  ),
  pictureBlocked: issue(
    'rest_blocked',
    'error',
    'A firewall is blocking NewsDesk',
    'The NewsDesk plugin did not get the request. The web server or a firewall in front of WordPress refused it.',
    'Ask your site admin or hosting company to allow POST requests to the address of the NewsDesk plugin.',
  ),
  headerStripped: issue(
    'auth_header_stripped',
    'error',
    'The site did not receive your sign-in',
    'You approved NewsDesk, but the web host removes sign-in details before WordPress sees them.',
    'Ask your host to pass the Authorization header to PHP.',
  ),
  badCredentials: issue(
    'bad_credentials',
    'error',
    'The site did not accept this username and password',
    'The password may be incomplete, or it may have been cancelled on the site.',
    'Copy the whole password again and check your username.',
  ),
}

export const user = (displayName: string, username: string, capabilities: Record<string, boolean>): RemoteUser => ({
  id: 7,
  username,
  displayName,
  avatarUrl: 'https://secure.gravatar.com/avatar/0?s=96',
  roles: ['custom_role'],
  capabilities,
})

export const siteCheck = (host: string, over: Partial<SiteCheck> = {}): SiteCheck => ({
  ok: !over.issues?.some((i) => i.severity === 'error'),
  siteUrl: `https://${host}`,
  restUrl: `https://${host}/wp-json/`,
  siteName: 'The Daily Example',
  timezone: 'Asia/Kolkata',
  gmtOffset: 5.5,
  wpVersion: '',
  // The sites of the "several" scenario that have the NewsDesk plugin (see review.ts), and any address with "companion".
  hasCompanion: /companion|plugin|harbourpost|samachar/.test(host),
  authorizeUrl: `https://${host}/wp-admin/authorize-application.php`,
  autoReturn: true,
  // An older version of the plugin ("companion") cannot give connection codes.
  pairUrl: host.includes('plugin') ? `${location.origin}/mock-site?mode=code&host=${host}` : '',
  issues: [],
  ...over,
})

const ago = (hours: number) => new Date(Date.now() - hours * 3_600_000).toISOString()

export const profile = (id: string, host: string, over: Partial<Profile> = {}): Profile => ({
  id,
  label: 'The Daily Example',
  color: '#1f5f8b',
  siteUrl: `https://${host}`,
  restUrl: `https://${host}/wp-json/`,
  siteName: over.label ?? 'The Daily Example',
  timezone: 'Asia/Kolkata',
  gmtOffset: 5.5,
  wpVersion: '7.2',
  hasCompanion: false,
  user: user('Asha Menon', 'asha', editorCaps),
  status: 'connected',
  connection: 'password',
  createdAt: ago(2000),
  lastUsedAt: null,
  lastSyncAt: null,
  ...over,
})

export const severalProfiles = (): Profile[] => [
  profile('p-harbour', 'harbourpost.example', { label: 'The Harbour Post', lastUsedAt: ago(1) }),
  profile('p-hindi', 'samachar.example', {
    label: 'जनपद समाचार',
    siteName: 'जनपद समाचार: उत्तर प्रदेश की ख़बरें',
    color: '#a23b2a',
    user: user('क्षितिज द्विवेदी', 'kshitij', writerCaps),
    lastUsedAt: ago(26),
  }),
  profile('p-valley', 'valleyledger.example', {
    label: 'Valley Ledger',
    siteName: 'The Valley Ledger and Weekly Advertiser',
    color: '#2f6b3a',
    user: user('Asha Menon', 'a.menon', authorCaps),
    status: 'needs_reconnect',
    lastUsedAt: ago(700),
  }),
  profile('p-offline', 'offline-gazette.example', {
    label: 'Hill Gazette',
    color: '#7a3b74',
    timezone: '',
    wpVersion: '',
    user: user('Asha Menon', 'asha', authorCaps),
  }),
]

export const defaultSettings: Settings = {
  theme: 'system',
  missedSchedule: 'ask',
  checkWordPressOrg: false,
  startAtLogin: false,
  activeProfileId: '',
  aiBaseUrl: '',
  aiModel: '',
  aiKeySet: false,
  autosaveHistoryDays: 30,
  checkUpdates: true,
}
