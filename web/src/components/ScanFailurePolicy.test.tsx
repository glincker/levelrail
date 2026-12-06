import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { ScanFailurePolicy } from './ScanFailurePolicy'
import { SecurityI18n } from '@/test/securityI18n'
import { createTestQueryClient } from '@/test/testQueryClient'

function res(body: unknown, status = 200): Response {
  return {
    ok: status >= 200 && status < 300,
    status,
    json: () => Promise.resolve(body),
    clone() {
      return this
    },
  } as unknown as Response
}

describe('ScanFailurePolicy', () => {
  let puts: unknown[]
  let value: string

  beforeEach(() => {
    puts = []
    value = 'open'
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
        const url =
          typeof input === 'string'
            ? input
            : input instanceof URL
              ? input.href
              : input.url
        if (init?.method === 'PUT') {
          puts.push(JSON.parse(init.body as string))
          value = (puts.at(-1) as { value: string }).value
          return Promise.resolve(
            res({ key: 'supply_chain.gate_on_scan_failure', value }),
          )
        }
        expect(url).toBe(
          '/api/v1/settings/runtime?keys=supply_chain.gate_on_scan_failure',
        )
        return Promise.resolve(
          res({
            settings: [
              {
                key: 'supply_chain.gate_on_scan_failure',
                kind: 'string',
                value,
                allowed_strings: ['open', 'closed'],
              },
            ],
          }),
        )
      }),
    )
  })

  it('switches to closed', async () => {
    const user = userEvent.setup()
    render(
      <SecurityI18n>
        <QueryClientProvider client={createTestQueryClient()}>
          <ScanFailurePolicy />
        </QueryClientProvider>
      </SecurityI18n>,
    )
    await user.click(await screen.findByRole('radio', { name: /closed/i }))
    await waitFor(() => expect(puts).toEqual([{ value: 'closed' }]))
  })

  it('renders nothing when the setting is unreadable', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(res({ settings: [] }))),
    )
    const { container } = render(
      <SecurityI18n>
        <QueryClientProvider client={createTestQueryClient()}>
          <ScanFailurePolicy />
        </QueryClientProvider>
      </SecurityI18n>,
    )
    await waitFor(() => expect(fetch).toHaveBeenCalled())
    expect(container).toBeEmptyDOMElement()
  })
})
