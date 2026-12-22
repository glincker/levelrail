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

  it('counts every server the API counts, failed rows included', () => {
    stub([])
    const server = (state: string, countedInBudget: boolean) => ({
      state,
      countedInBudget,
      releasedAt: '',
    })
    const withServers = {
      ...hub,
      servers: {
        items: [
          server('running', true),
          server('failed', true),
          server('failed', false),
        ],
      },
    } as unknown as ProviderHub
    renderWithQueryI18n(<SpendBudgetCard hub={withServers} />)
    expect(screen.getByText('2 servers counted')).toBeTruthy()
  })
})
