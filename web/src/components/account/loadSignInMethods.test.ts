import { QueryClient } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { loadSignInMethods } from './loadSignInMethods'

const client = () =>
  new QueryClient({ defaultOptions: { queries: { retry: false } } })

const respond = (status: number) =>
  vi.stubGlobal(
    'fetch',
    vi.fn(() => Promise.resolve(new Response('{}', { status }))),
  )

afterEach(() => vi.unstubAllGlobals())

describe('loadSignInMethods', () => {
  it('asks for a user account on 401', async () => {
    respond(401)
    await expect(loadSignInMethods(client())).resolves.toEqual({
      userAccountRequired: true,
    })
  })

  it('still fails on other errors', async () => {
    respond(500)
    await expect(loadSignInMethods(client())).rejects.toThrow()
  })
})
