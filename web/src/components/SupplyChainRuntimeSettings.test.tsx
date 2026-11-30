import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { SupplyChainRuntimeSettings } from './SupplyChainRuntimeSettings'
import { SecurityI18n } from '@/test/securityI18n'
import { createTestQueryClient } from '@/test/testQueryClient'

function res(body: unknown): Response {
  return {
    ok: true,
    status: 200,
    json: () => Promise.resolve(body),
    clone() {
      return this
    },
  } as unknown as Response
}

describe('SupplyChainRuntimeSettings', () => {
  let puts: { url: string; body: unknown }[]
  let settings: { key: string; kind: string; value: unknown }[]

  beforeEach(() => {
    puts = []
    settings = [
      { key: 'supply_chain.image_sbom_enabled', kind: 'bool', value: false },
      { key: 'supply_chain.rescan_hours', kind: 'int', value: 0 },
      { key: 'supply_chain.rescan_max_per_pass', kind: 'int', value: 3 },
    ]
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
          puts.push({ url, body: JSON.parse(init.body as string) })
          return Promise.resolve(res({}))
        }
        return Promise.resolve(res({ settings }))
      }),
    )
  })

  function view() {
    render(
      <SecurityI18n>
        <QueryClientProvider client={createTestQueryClient()}>
          <SupplyChainRuntimeSettings />
        </QueryClientProvider>
      </SecurityI18n>,
    )
  }

  it('turns the image SBOM on', async () => {
    const user = userEvent.setup()
    view()
    await user.click(
      await screen.findByRole('checkbox', { name: /scan images deployed/i }),
    )
    await waitFor(() =>
      expect(puts).toEqual([
        {
          url: '/api/v1/settings/runtime/supply_chain.image_sbom_enabled',
          body: { value: true },
        },
      ]),
    )
  })

  it('saves only the changed rescan value and rejects an out of range one', async () => {
    const user = userEvent.setup()
    view()
    const hours = await screen.findByLabelText(/rescan running releases/i)
    const save = screen.getByRole('button', { name: /save rescan/i })
    expect(save).toBeDisabled()
    await user.clear(hours)
    await user.type(hours, '99999')
    expect(save).toBeDisabled()
    await user.clear(hours)
    await user.type(hours, '24')
    await user.click(save)
    await waitFor(() =>
      expect(puts).toEqual([
        {
          url: '/api/v1/settings/runtime/supply_chain.rescan_hours',
          body: { value: '24' },
        },
      ]),
    )
  })

  it('renders nothing when the settings are not readable', async () => {
    settings = []
    view()
    await waitFor(() => expect(fetch).toHaveBeenCalled())
    expect(screen.queryByRole('checkbox')).not.toBeInTheDocument()
  })
})
