import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { PreviewPrEnvEditor } from './PreviewPrEnvEditor'
import { createTestQueryClient } from '@/test/testQueryClient'

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('PreviewPrEnvEditor', () => {
  it('asks before it removes a variable', async () => {
    const fetchMock = vi.fn((_url: string, init?: RequestInit) =>
      Promise.resolve(
        init?.method === 'DELETE'
          ? new Response(null, { status: 204 })
          : new Response(
              JSON.stringify([
                { id: 'p1', key: 'API_KEY', value: '', secret: true },
              ]),
              { status: 200 },
            ),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    render(
      <QueryClientProvider client={createTestQueryClient()}>
        <PreviewPrEnvEditor appName="web" prNumber={7} />
      </QueryClientProvider>,
    )
    const deleted = () =>
      fetchMock.mock.calls.some(([, init]) => init?.method === 'DELETE')

    fireEvent.click(screen.getByRole('button', { name: /prEnv\.button/ }))
    fireEvent.click(await screen.findByRole('button', { name: 'prEnv.remove' }))
    expect(deleted()).toBe(false)
    fireEvent.click(
      screen.getByRole('button', { name: 'removeScoped.confirm' }),
    )
    await waitFor(() => {
      expect(deleted()).toBe(true)
    })
  })
})
