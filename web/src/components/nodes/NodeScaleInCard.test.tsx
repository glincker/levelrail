import type { ReactNode } from 'react'
import { render, screen } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { createTestQueryClient } from '@/test/testQueryClient'
import { NodesI18n } from '@/test/nodesI18n'
import { NodeScaleInCard } from './NodeScaleInCard'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: ReactNode }) => <a href="#x">{children}</a>,
}))

afterEach(() => vi.unstubAllGlobals())

function show(body: unknown, status = 200) {
  vi.stubGlobal(
    'fetch',
    vi.fn(() =>
      Promise.resolve(new Response(JSON.stringify(body), { status })),
    ),
  )
  return render(
    <QueryClientProvider client={createTestQueryClient()}>
      <NodesI18n>
        <NodeScaleInCard />
      </NodesI18n>
    </QueryClientProvider>,
  )
}

describe('NodeScaleInCard', () => {
  it('lists idle nodes with the monthly saving', async () => {
    show({
      enabled: false,
      dry_run_only: true,
      idle_minutes: 30,
      candidates: [
        {
          node_id: 'n1',
          node_name: 'worker-1',
          pool: 'batch',
          idle_minutes: 45,
          monthly_price: 12,
        },
      ],
      monthly_saving: 12,
      unpriced_candidates: 0,
    })
    expect(await screen.findByText('worker-1')).toBeInTheDocument()
    expect(screen.getByText(/Monthly saving: 12\.00/)).toBeInTheDocument()
  })

  it('reads a null candidate list as none idle', async () => {
    show({
      enabled: true,
      dry_run_only: true,
      idle_minutes: 30,
      candidates: null,
      monthly_saving: 0,
      unpriced_candidates: 0,
    })
    expect(await screen.findByText(/30 minutes/)).toBeInTheDocument()
  })
})
