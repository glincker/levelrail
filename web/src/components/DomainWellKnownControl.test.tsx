import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { DomainWellKnownControl } from './DomainWellKnownControl'
import { createTestQueryClient } from '@/test/testQueryClient'
import { AllI18n } from '@/test/allI18n'

describe('DomainWellKnownControl', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('saves the starter security.txt for this domain', async () => {
    const fetchMock = vi.fn<
      (input: RequestInfo | URL, init?: RequestInit) => Promise<Response>
    >(() =>
      Promise.resolve({
        ok: true,
        status: 200,
        json: () =>
          Promise.resolve({
            domain: 'app.example.com',
            max_bytes: 131072,
            files: [],
          }),
      } as unknown as Response),
    )
    vi.stubGlobal('fetch', fetchMock)
    render(
      <QueryClientProvider client={createTestQueryClient()}>
        <AllI18n>
          <DomainWellKnownControl appName="demo-app" domain="app.example.com" />
        </AllI18n>
      </QueryClientProvider>,
    )

    const user = userEvent.setup()
    await user.click(await screen.findByRole('button', { name: 'Add file' }))
    await user.click(screen.getByRole('button', { name: 'Save file' }))

    await waitFor(() => {
      const put = fetchMock.mock.calls.find(([, i]) => i?.method === 'PUT')
      expect(put?.[0]).toContain('/well-known/security.txt')
      expect(put?.[1]?.body).toContain('mailto:security@app.example.com')
    })
  })

  it('offers no save when the current files could not be read', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          new Response(JSON.stringify({ error: 'store unavailable' }), {
            status: 500,
          }),
        ),
      ),
    )
    render(
      <QueryClientProvider client={createTestQueryClient()}>
        <AllI18n>
          <DomainWellKnownControl appName="demo-app" domain="app.example.com" />
        </AllI18n>
      </QueryClientProvider>,
    )

    expect(
      await screen.findAllByRole('button', { name: /try again|retry/i }),
    ).not.toHaveLength(0)
    expect(screen.queryByRole('button', { name: 'Add file' })).toBeNull()
  })
})
