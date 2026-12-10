import { createMockFetch, type Scenario } from './server'

const KEY = 'newsdesk.mock'

/** Answers /api calls in the browser. ?mock=NAME starts a scenario; a reload keeps its state. */
export function installMock() {
  const url = new URL(location.href)
  const scenario = url.searchParams.get('mock') as Scenario | null
  if (scenario) {
    sessionStorage.removeItem(KEY)
    url.searchParams.delete('mock')
    history.replaceState(null, '', url)
  }
  const mock = createMockFetch({
    scenario: scenario ?? undefined,
    saved: sessionStorage.getItem(KEY),
    onChange: (state) => sessionStorage.setItem(KEY, state),
  })
  const real = window.fetch
  window.fetch = (input, init) => (String(input).startsWith('/api/') ? mock(input, init) : real(input, init))
}

/** Stands in for the approval page on the user's WordPress site. */
export function MockSite() {
  const manual = new URLSearchParams(location.search).get('mode') === 'manual'
  return (
    <main className="mx-auto max-w-lg space-y-4 p-10">
      <h1 className="text-2xl font-bold">Pretend WordPress site (mock)</h1>
      <p>On a real site you sign in here and approve NewsDesk.</p>
      {manual ? (
        <p>
          Your new password for NewsDesk is: <code className="block p-3 text-lg">abcd EFGH 1234 ijkl MNOP 5678</code>
        </p>
      ) : (
        <p>Go back to the NewsDesk tab. The mock answers by itself after a few seconds.</p>
      )}
    </main>
  )
}
