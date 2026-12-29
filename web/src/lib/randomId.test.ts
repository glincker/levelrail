import { renderHook } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { createElement, type ReactNode } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { promoteApp } from '../queries/promote'
import { useCreateScheduledDeploy } from '../queries/scheduledDeploys'
import { randomId } from './randomId'

// Plain http:// pages have getRandomValues but no randomUUID.
const webCrypto = globalThis.crypto

describe('randomId without crypto.randomUUID', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  function stubPlainHttp() {
    vi.stubGlobal('crypto', {
      getRandomValues: (a: Uint8Array<ArrayBuffer>) =>
        webCrypto.getRandomValues(a),
    })
  }

  it('returns a new 32 character hex key', () => {
    stubPlainHttp()
    const first = randomId()
    expect(first).toMatch(/^[0-9a-f]{32}$/)
    expect(randomId()).not.toBe(first)
  })

  it('a scheduled promote still sends its key', async () => {
    stubPlainHttp()
    const send = vi.fn<typeof fetch>(() =>
      Promise.resolve(new Response('{}', { status: 200 })),
    )
    vi.stubGlobal('fetch', send)
    await promoteApp('web', {
      to: 'prod',
      target: 'web-prod',
      runAt: '2030-01-01T00:00:00Z',
    })
    const headers = send.mock.calls[0]?.[1]?.headers as Record<string, string>
    expect(headers['Idempotency-Key']).toMatch(/^[0-9a-f]{32}$/)
  })

  it('a scheduled deploy still sends its key', async () => {
    stubPlainHttp()
    const send = vi.fn<typeof fetch>(() =>
      Promise.resolve(new Response('{}', { status: 200 })),
    )
    vi.stubGlobal('fetch', send)
    const client = new QueryClient()
    const { result } = renderHook(() => useCreateScheduledDeploy('web'), {
      wrapper: ({ children }: { children: ReactNode }) =>
        createElement(QueryClientProvider, { client }, children),
    })
    await result.current.mutateAsync({} as never)
    const headers = send.mock.calls[0]?.[1]?.headers as Record<string, string>
    expect(headers['Idempotency-Key']).toMatch(/^[0-9a-f]{32}$/)
  })
})
