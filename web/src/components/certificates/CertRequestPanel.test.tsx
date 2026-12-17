import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '../../test/allI18n'
import { CertRequestPanel } from './CertRequestPanel'

const row = (id: string, status: string) => ({
  id,
  name: id,
  sans: [`${id}.example.test`],
  status,
})

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('CertRequestPanel past requests', () => {
  it('hides them behind a toggle and removes one after a confirm', async () => {
    const calls: string[] = []
    const items = [row('waiting', 'pending'), row('old', 'expired')]
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string, init?: RequestInit) => {
        calls.push(`${init?.method ?? 'GET'} ${url}`)
        return Promise.resolve(
          init?.method === 'DELETE'
            ? new Response(null, { status: 204 })
            : new Response(JSON.stringify({ items }), { status: 200 }),
        )
      }),
    )
    render(
      <QueryClientProvider
        client={
          new QueryClient({ defaultOptions: { queries: { retry: false } } })
        }
      >
        <AllI18n>
          <CertRequestPanel />
        </AllI18n>
      </QueryClientProvider>,
    )

    const toggle = await screen.findByRole('button', {
      name: 'Show 1 past request',
    })
    expect(
      screen.queryByRole('button', { name: 'Remove request old' }),
    ).toBeNull()
    fireEvent.click(toggle)
    expect(screen.getByText('Expired')).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: 'Remove request old' }))
    fireEvent.click(await screen.findByRole('button', { name: 'Remove' }))
    await waitFor(() => {
      expect(calls).toContain('DELETE /api/v1/tls/library-requests/old/record')
    })
  })
})
