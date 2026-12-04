import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ApiError, shouldRetryQuery } from './apiError'
import {
  bootSession,
  endSessionIfGone,
  readAuthMeta,
  takeExpiredAtBoot,
} from './authBoot'
import {
  clearStoredUsername,
  getStoredUsername,
  setStoredUsername,
} from './authStore'

function answer(status: number, body: unknown = {}) {
  const fn = vi.fn(() =>
    Promise.resolve(new Response(JSON.stringify(body), { status })),
  )
  vi.stubGlobal('fetch', fn)
  return fn
}

const noPrime = () => Promise.resolve()

function setMeta(content: string) {
  const meta = document.createElement('meta')
  meta.name = 'app-auth'
  meta.content = content
  document.head.append(meta)
}

describe('boot auth', () => {
  beforeEach(() => {
    clearStoredUsername()
    takeExpiredAtBoot()
  })
  afterEach(() => {
    vi.unstubAllGlobals()
    document.head.querySelector('meta[name="app-auth"]')?.remove()
  })

  it('never retries a 401', () => {
    expect(shouldRetryQuery(0, new ApiError(401, 'x'))).toBe(false)
    expect(shouldRetryQuery(0, new ApiError(500, 'x'))).toBe(true)
  })

  it('forgets a remembered session the server rejects, with one request', async () => {
    setStoredUsername('dev')
    const fetchFn = answer(401)
    expect((await bootSession(noPrime)).state).toBe('anonymous')
    expect(getStoredUsername()).toBeNull()
    expect(fetchFn).toHaveBeenCalledTimes(1)
    expect(takeExpiredAtBoot()).toBe(true)
    expect(takeExpiredAtBoot()).toBe(false)
  })

  it('takes the username from the server', async () => {
    answer(200, { username: 'real' })
    expect((await bootSession(noPrime)).state).toBe('authenticated')
    expect(getStoredUsername()).toBe('real')
  })

  it('keeps the remembered session when the server gives no answer', async () => {
    setStoredUsername('dev')
    answer(502)
    expect((await bootSession(noPrime)).state).toBe('unknown')
    expect(getStoredUsername()).toBe('dev')
    vi.stubGlobal('fetch', () => Promise.reject(new TypeError('offline')))
    expect((await bootSession(noPrime)).state).toBe('unknown')
  })

  it('trusts the meta tag without a request', async () => {
    setMeta('{"state":"authenticated","username":"meta","needs_setup":false}')
    const fetchFn = answer(500)
    expect(await bootSession(noPrime)).toMatchObject({
      state: 'authenticated',
      username: 'meta',
      needsSetup: false,
    })
    expect(fetchFn).not.toHaveBeenCalled()
  })

  it('lets a shell 401 outrank the meta tag', async () => {
    setMeta('{"state":"authenticated","username":"meta"}')
    const auth = await bootSession((reject) => {
      reject()
      return Promise.resolve()
    })
    expect(auth.state).toBe('anonymous')
    expect(getStoredUsername()).toBeNull()
  })

  it('ignores a malformed or undecided meta tag', () => {
    setMeta('{"state":"unknown"}')
    expect(readAuthMeta()).toBeNull()
    document.head
      .querySelector('meta[name="app-auth"]')
      ?.setAttribute('content', 'nope')
    expect(readAuthMeta()).toBeNull()
  })

  it('ends the session on a mutation 401 only when the session is gone', async () => {
    setStoredUsername('dev')
    const end = vi.fn()
    answer(200, { username: 'dev' })
    await endSessionIfGone(
      new ApiError(401, 'current password is incorrect'),
      end,
    )
    expect(end).not.toHaveBeenCalled()
    answer(401)
    await endSessionIfGone(new ApiError(401, 'authentication required'), end)
    expect(end).toHaveBeenCalledTimes(1)
  })
})
