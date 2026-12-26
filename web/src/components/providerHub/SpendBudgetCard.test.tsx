import { cleanup, fireEvent, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { ProviderHub } from '@/lib/providerHub'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import { SpendBudgetCard } from './SpendBudgetCard'

vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({ can: () => true }),
}))

const hub = {
  provider: { id: 'scaleway' },
  servers: { items: [] },
  spend: { currency: 'EUR', budgets: [] },
} as unknown as ProviderHub

const row = (
  scope_type: string,
  scope_id: string,
  provider: string,
  version: number,
) => ({
  scope_type,
  scope_id,
  provider,
  amount: '50',
  currency: 'EUR',
  enforcement: 'lock',
  warn_threshold_percent: 80,
  version,
})

function stub(items: unknown[]) {
  const puts: unknown[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn(async (_url: string, init?: RequestInit) => {
      await Promise.resolve()
      if (init?.method === 'PUT') puts.push(JSON.parse(init.body as string))
      return new Response(JSON.stringify({ items }), { status: 200 })
    }),
  )
  return puts
}

async function save() {
  // The label reads Saving while a previous write is still in flight.
  const button = await screen.findByRole('button', { name: 'Save limit' })
  await waitFor(() => {
    expect((button as HTMLButtonElement).disabled).toBe(false)
  })
  fireEvent.click(button)
}

const type = (label: string, value: string) => {
  fireEvent.change(screen.getByLabelText(label), { target: { value } })
}

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

describe('SpendBudgetCard', () => {
  it('sends version 0 when only other budgets exist', async () => {
    const puts = stub([
      row('instance', '', '', 4),
      row('team', 't1', 'scaleway', 7),
      row('instance', '', 'hetzner', 2),
    ])
    renderWithQueryI18n(<SpendBudgetCard hub={hub} />)
    await screen.findByDisplayValue('t1')
    type('Scope', 'instance')
    type('Monthly limit', '20')
    await save()
    await waitFor(() => {
      expect(puts).toEqual([
        expect.objectContaining({
          scope_type: 'instance',
          scope_id: '',
          provider: 'scaleway',
          version: 0,
        }),
      ])
    })
  })

  it('follows the exact row when the scope and id change', async () => {
    const puts = stub([
      row('instance', '', 'scaleway', 3),
      row('team', 't1', 'scaleway', 7),
    ])
    renderWithQueryI18n(<SpendBudgetCard hub={hub} />)
    await screen.findByDisplayValue('50')
    type('Scope', 'team')
    await save()
    await waitFor(() => {
      expect(puts).toHaveLength(1)
    })
    type('Team or user id', 't2')
    type('Monthly limit', '20')
    await save()
    await waitFor(() => {
      expect(puts).toEqual([
        expect.objectContaining({ scope_id: 't1', version: 7 }),
        expect.objectContaining({ scope_id: 't2', version: 0 }),
      ])
    })
  })

  it('edits the blocking all-provider budget and keeps its other limits', async () => {
    const puts = stub([
      {
        ...row('instance', '', '', 4),
        id: 'all',
        max_price_per_server: '30',
        note: 'ops cap',
      },
    ])
    const blocked = {
      ...hub,
      spend: {
        currency: 'EUR',
        budgets: [
          {
            id: 'all',
            scope: 'instance',
            limitMicros: 50_000_000,
            usedMicros: 50_000_000,
            warnPercent: 80,
            state: 'blocked',
          },
        ],
      },
    } as unknown as ProviderHub
    renderWithQueryI18n(<SpendBudgetCard hub={blocked} />)
    await screen.findByText('Blocking new servers: All providers, Instance')
    type('Monthly limit', '80')
    type('At limit', 'warn')
    await save()
    await waitFor(() => {
      expect(puts).toEqual([
        expect.objectContaining({
          provider: '',
          version: 4,
          amount: '80',
          enforcement: 'warn',
          max_price_per_server: '30',
          note: 'ops cap',
        }),
      ])
    })
  })

  it('deletes the shown budget only after confirming', async () => {
    const calls: string[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn(async (url: string, init?: RequestInit) => {
        await Promise.resolve()
        if (init?.method === 'DELETE') {
          calls.push(url)
          return new Response(null, { status: 204 })
        }
        const items = [{ ...row('instance', '', 'scaleway', 3), id: 'b1' }]
        return new Response(JSON.stringify({ items }), { status: 200 })
      }),
    )
    renderWithQueryI18n(<SpendBudgetCard hub={hub} />)
    fireEvent.click(await screen.findByRole('button', { name: 'Delete limit' }))
    expect(calls).toHaveLength(0)
    fireEvent.click(screen.getByRole('button', { name: 'Delete budget' }))
    await screen.findByText('Budget deleted.')
    expect(calls).toEqual(['/api/v1/spend-budgets/b1'])
  })

  it('shows the API server counts, not the loaded page', () => {
    stub([])
    const paged = {
      ...hub,
      spend: {
        ...hub.spend,
        countedServers: 240,
        unknownOutcomeServers: 3,
      },
    }
    renderWithQueryI18n(<SpendBudgetCard hub={paged} />)
    expect(
      screen.getByText('240 servers counted (3 with unknown outcome)'),
    ).toBeTruthy()
  })

  it('lists the servers counted against the shown budget', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async (url: string) => {
        await Promise.resolve()
        const items = [{ ...row('instance', '', 'scaleway', 3), id: 'b1' }]
        const scopes = [
          {
            budget_id: 'b1',
            unpriced_servers: 1,
            servers: [
              {
                id: 's1',
                name: 'web-1',
                size: 'DEV1-S',
                monthly_price: '12',
                currency: 'EUR',
              },
            ],
          },
        ]
        const body = url.endsWith('/summary') ? { scopes } : { items }
        return new Response(JSON.stringify(body), { status: 200 })
      }),
    )
    const shown = {
      ...hub,
      spend: {
        currency: 'EUR',
        budgets: [
          {
            id: 'b1',
            scope: 'instance',
            limitMicros: 50_000_000,
            usedMicros: 12_000_000,
            warnPercent: 80,
            state: 'ok',
          },
        ],
      },
    } as unknown as ProviderHub
    renderWithQueryI18n(<SpendBudgetCard hub={shown} />)
    expect(await screen.findByText('web-1')).toBeTruthy()
    expect(
      screen.getByText('Servers counted against this budget (1)'),
    ).toBeTruthy()
    expect(
      screen.getByText('Servers with no known price, left out of the total: 1'),
    ).toBeTruthy()
  })
})
