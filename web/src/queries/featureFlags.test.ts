import { createElement, type ReactNode } from 'react'
import { renderHook, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { evaluateFeatureFlag, useFleetFeatureFlags } from './featureFlags'

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('evaluateFeatureFlag', () => {
  it('sends attributes in a header, never in the URL', async () => {
    const fetchMock = vi.fn<typeof fetch>(() =>
      Promise.resolve(new Response('{"key":"beta","enabled":true}')),
    )
    vi.stubGlobal('fetch', fetchMock)

    await expect(
      evaluateFeatureFlag('beta', {
        environment: 'staging',
        identifier: '',
        attributes: { plan: 'pro' },
      }),
    ).resolves.toBe(true)

    expect(fetchMock).toHaveBeenCalledWith(
      '/api/v1/flags/evaluate/beta?environment=staging',
      { headers: { 'X-Flag-Attributes': 'plan=pro' } },
    )
  })
})

describe('useFleetFeatureFlags', () => {
  it('reads every app in one request and groups flags by key', async () => {
    const fetchMock = vi.fn((url: string) =>
      Promise.resolve(
        new Response(
          JSON.stringify(
            url.endsWith('/api/v1/apps-feature-flags')
              ? { apps: { web: [{ key: 'beta' }], api: [{ key: 'beta' }] } }
              : [{ name: 'api' }, { name: 'web' }],
          ),
        ),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    const client = new QueryClient()

    const { result } = renderHook(() => useFleetFeatureFlags(), {
      wrapper: ({ children }: { children: ReactNode }) =>
        createElement(QueryClientProvider, { client }, children),
    })

    await waitFor(() => expect(result.current.flags).toHaveLength(1))
    expect(result.current.flags[0]?.apps.map((a) => a.app)).toEqual([
      'api',
      'web',
    ])
    expect(fetchMock).toHaveBeenCalledTimes(2)
  })
})
