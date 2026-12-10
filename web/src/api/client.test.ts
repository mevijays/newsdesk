import { describe, expect, it, vi } from 'vitest'
import { api, ApiError, APP_STOPPED, errorText, onSessionEnded } from './client'

const answer = (body: BodyInit | null, status = 200) => {
  const fetch = vi.fn(async (_path: string, _init: RequestInit) => new Response(body, { status }))
  vi.stubGlobal('fetch', fetch)
  return fetch
}
const failure = (p: Promise<unknown>) => p.then(() => expect.fail('should reject'), (e: ApiError) => e)

describe('api client', () => {
  it('sends the X-NewsDesk header on every method except GET', async () => {
    const fetch = answer('{}')
    const sent = () => new Headers(fetch.mock.lastCall![1].headers).get('X-NewsDesk')
    await api.getSettings()
    expect(sent()).toBeNull()
    await api.updateSettings({ theme: 'dark' })
    expect(sent()).toBe('1')
    await api.deleteProfile('a/b')
    expect(sent()).toBe('1')
    expect(fetch.mock.lastCall![0]).toBe('/api/profiles/a%2Fb')
  })

  it('turns an error body into an ApiError with code and issue', async () => {
    const issue = { code: 'rest_blocked', severity: 'error', title: 'Blocked', detail: 'd', fix: 'f' }
    answer(JSON.stringify({ error: { code: 'rest_blocked', message: 'm', issue } }), 422)
    const err = await failure(api.startConnection({ url: 'x' }))
    expect(err).toBeInstanceOf(ApiError)
    expect(err).toMatchObject({ status: 422, code: 'rest_blocked', message: 'm', issue })
    expect(errorText(err)).toBe('Blocked')
  })

  it('handles errors without a JSON body', async () => {
    answer('<html>', 500)
    expect(await failure(api.bootstrap())).toMatchObject({ status: 500, code: 'internal' })
  })

  it('rejects a page served in place of data', async () => {
    answer('<!doctype html>')
    expect(await failure(api.bootstrap())).toMatchObject({ code: 'internal' })
  })

  it('reports a service that does not answer', async () => {
    vi.stubGlobal('fetch', () => Promise.reject(new TypeError('Failed to fetch')))
    expect(await failure(api.bootstrap())).toMatchObject({ status: 0, code: APP_STOPPED })
  })

  it('accepts answers without a body', async () => {
    answer(null, 204)
    await expect(api.cancelConnection('c')).resolves.toBeUndefined()
    answer(null, 202)
    await expect(api.quit()).resolves.toBeUndefined()
  })

  it('announces the end of the session on 401 only', async () => {
    const ended = vi.fn()
    const stop = onSessionEnded(ended)
    answer('{"error":{"code":"bad_origin","message":"m"}}', 403)
    await failure(api.quit())
    expect(ended).not.toHaveBeenCalled()
    answer('{"error":{"code":"session_required","message":"m"}}', 401)
    expect(await failure(api.quit())).toMatchObject({ code: 'session_required' })
    expect(ended).toHaveBeenCalledOnce()
    stop()
    await failure(api.quit())
    expect(ended).toHaveBeenCalledOnce()
  })
})
