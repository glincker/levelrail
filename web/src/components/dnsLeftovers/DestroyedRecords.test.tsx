import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import '../../i18n'
import { DestroyedRecords } from './DestroyedRecords'

describe('DestroyedRecords', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('lists destroyed-server records and never calls a failed zone clean', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((input: string) => {
        if (input.includes('broken.test')) {
          return Promise.resolve(new Response('{}', { status: 502 }))
        }
        return Promise.resolve(
          Response.json({
            zone: 'example.com',
            references_checked: true,
            records: [
              {
                name: 'gone',
                fqdn: 'gone.example.com',
                type: 'A',
                values: ['198.51.100.9'],
                group: 'unserved',
                reason: 'released_address',
                deletable: true,
              },
              {
                name: 'old',
                fqdn: 'old.example.com',
                type: 'A',
                values: ['203.0.113.1'],
                group: 'unserved',
                reason: 'nothing_serves',
                deletable: true,
              },
            ],
          }),
        )
      }),
    )
    render(
      <QueryClientProvider client={new QueryClient()}>
        <DestroyedRecords zones={['example.com', 'broken.test']} />
      </QueryClientProvider>,
    )
    expect(await screen.findByRole('checkbox')).not.toBeChecked()
    expect(screen.queryByText(/old\.example\.com/)).toBeNull()
    expect(screen.getByRole('alert')).toHaveTextContent('broken.test')
  })
})
