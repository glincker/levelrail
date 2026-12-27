import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import '../../i18n'
import { LeftoverPanel } from './LeftoverPanel'

describe('LeftoverPanel', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('ticks nothing for the user', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          Response.json({
            zone: 'example.com',
            address_known: true,
            public_addresses: ['203.0.113.1'],
            restricted: false,
            references_checked: true,
            records: [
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
        ),
      ),
    )
    render(
      <QueryClientProvider client={new QueryClient()}>
        <LeftoverPanel zone="example.com" />
      </QueryClientProvider>,
    )
    const box = await screen.findByRole('checkbox')
    expect(box).not.toBeChecked()
    expect(screen.getByRole('button')).toBeDisabled()
  })

  it('deletes nothing when the backup cannot be saved', async () => {
    const calls: string[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((input: string) => {
        calls.push(input)
        if (input.includes('/records/export')) {
          return Promise.resolve(new Response('{}', { status: 502 }))
        }
        return Promise.resolve(
          Response.json({
            zone: 'example.com',
            address_known: true,
            public_addresses: ['203.0.113.1'],
            restricted: false,
            references_checked: true,
            records: [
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
        <LeftoverPanel zone="example.com" />
      </QueryClientProvider>,
    )
    fireEvent.click(await screen.findByRole('checkbox'))
    fireEvent.click(screen.getByRole('button', { name: /delete selected/i }))
    fireEvent.click(
      await screen.findByRole('button', { name: /delete records/i }),
    )
    await screen.findByRole('alert')
    expect(calls.some((c) => c.endsWith('/leftovers/delete'))).toBe(false)
  })

  it('warns that a released address may be in use again', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          Response.json({
            zone: 'example.com',
            address_known: true,
            public_addresses: ['203.0.113.1'],
            restricted: false,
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
            ],
          }),
        ),
      ),
    )
    render(
      <QueryClientProvider client={new QueryClient()}>
        <LeftoverPanel zone="example.com" />
      </QueryClientProvider>,
    )
    expect(await screen.findByRole('note')).toHaveTextContent(/another machine/)
  })
})
