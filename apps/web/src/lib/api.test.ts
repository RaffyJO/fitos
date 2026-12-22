import { beforeEach, describe, expect, it, vi } from 'vitest'
import { api, ApiError } from './api'

interface FakeInit {
  status?: number
  body?: string
}

function fakeResponse({ status = 200, body = '' }: FakeInit): Response {
  return {
    status,
    ok: status >= 200 && status < 300,
    text: async () => body,
  } as unknown as Response
}

function mockFetch(init: FakeInit) {
  const fn = vi.fn().mockResolvedValue(fakeResponse(init))
  vi.stubGlobal('fetch', fn)
  return fn
}

beforeEach(() => {
  vi.unstubAllGlobals()
})

describe('api client', () => {
  it('sends cookies on every request', async () => {
    const fetchMock = mockFetch({ body: '{"registration_mode":"invite","garmin_enabled":false,"ai_enabled":false,"version":"dev"}' })

    const config = await api.publicConfig()

    expect(config.registration_mode).toBe('invite')
    expect(fetchMock).toHaveBeenCalledTimes(1)
    const [, init] = fetchMock.mock.calls[0] as [string, RequestInit]
    expect(init.credentials).toBe('include')
  })

  it('omits the CSRF header when no token cookie exists', async () => {
    const fetchMock = mockFetch({ body: '{"user":{"id":"1"}}' })

    await api.login('a@b.co', 'secret')

    const [, init] = fetchMock.mock.calls[0] as [string, RequestInit]
    const headers = init.headers as Record<string, string>
    expect(headers['X-CSRF-Token']).toBeUndefined()
    expect(init.method).toBe('POST')
  })

  it('echoes the CSRF cookie on unsafe methods', async () => {
    document.cookie = 'fitos_csrf=token-123'
    const fetchMock = mockFetch({ body: '{"unit_system":"metric","timezone":"UTC","week_starts_on":1,"locale":"en","default_rest_seconds":120,"effort_scale":"none","sex_for_load_model":null,"version":2}' })

    await api.updateSettings({ unit_system: 'metric', version: 1 })

    const [, init] = fetchMock.mock.calls[0] as [string, RequestInit]
    const headers = init.headers as Record<string, string>
    expect(headers['X-CSRF-Token']).toBe('token-123')
  })

  it('turns a problem document into a typed error with field issues', async () => {
    mockFetch({
      status: 422,
      body: JSON.stringify({
        type: 'about:blank',
        title: 'Unprocessable Content',
        status: 422,
        code: 'validation_failed',
        detail: 'some fields need attention',
        errors: [{ field: 'email', message: 'enter a valid email address' }],
      }),
    })

    const error = await api.login('nope', 'x').catch((e: unknown) => e)

    expect(error).toBeInstanceOf(ApiError)
    const apiError = error as ApiError
    expect(apiError.status).toBe(422)
    expect(apiError.code).toBe('validation_failed')
    expect(apiError.fieldErrors()).toEqual({ email: 'enter a valid email address' })
  })

  it('flags 401 as unauthenticated rather than a generic failure', async () => {
    mockFetch({
      status: 401,
      body: '{"type":"about:blank","title":"Unauthorized","status":401,"code":"authentication_required"}',
    })

    const error = (await api.me().catch((e: unknown) => e)) as ApiError

    expect(error.isUnauthenticated()).toBe(true)
  })

  it('returns undefined for 204 responses', async () => {
    mockFetch({ status: 204 })

    await expect(api.logout()).resolves.toBeUndefined()
  })

  it('falls back to a readable message when the body is not JSON', async () => {
    mockFetch({ status: 500, body: '<html>gateway</html>' })

    const error = (await api.me().catch((e: unknown) => e)) as ApiError

    expect(error).toBeInstanceOf(ApiError)
    expect(error.message).toContain('500')
  })

  it('requests the analytics window with the caller bounds', async () => {
    const fetchMock = mockFetch({ body: '{"timezone":"UTC","weeks":[],"months":[],"sources":{}}' })

    await api.analytics({ weeks: 12, months: 6 })

    const [url] = fetchMock.mock.calls[0] as [string]
    expect(url).toBe('/api/v1/stats/analytics?weeks=12&months=6')
  })
})
