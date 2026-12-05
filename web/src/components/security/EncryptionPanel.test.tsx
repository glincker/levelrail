import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import '../../i18n'
import { encryptionKey } from '../../queries/securityEncryption'
import { EncryptionPanel } from './EncryptionPanel'

describe('EncryptionPanel', () => {
  it('shows each state with its reason, fix and hidden row count', async () => {
    const client = new QueryClient({
      defaultOptions: { queries: { staleTime: Infinity, retry: false } },
    })
    client.setQueryData(encryptionKey, {
      checked_at: '2026-12-04T00:00:00Z',
      sections: [
        {
          id: 'mesh',
          total: 3,
          rows: [
            {
              id: 'n1',
              name: 'worker-1',
              state: 'not_encrypted',
              code: 'mesh_off',
              reason: 'x',
              how_to: 'y',
              link: '/network',
            },
          ],
        },
      ],
    })
    render(
      <QueryClientProvider client={client}>
        <EncryptionPanel />
      </QueryClientProvider>,
    )
    expect(await screen.findByText('Not encrypted')).toBeInTheDocument()
    expect(screen.getByText('worker-1')).toBeInTheDocument()
    expect(screen.getByText(/node mesh is off/)).toBeInTheDocument()
    expect(screen.getByText(/2 more not shown/)).toBeInTheDocument()
    expect(screen.getByRole('link')).toHaveAttribute('href', '/network')
  })
})
