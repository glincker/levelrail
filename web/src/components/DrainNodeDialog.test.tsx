import { fireEvent, render, screen } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import nodesEn from '../locales/en/nodes.json'
import { DrainNodeDialog } from './DrainNodeDialog'
import type { NodeResource } from '../types/nodeDetail'
import { createTestQueryClient } from '@/test/testQueryClient'

void i18next.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['nodes'],
  defaultNS: 'nodes',
  resources: { en: { nodes: nodesEn } },
  interpolation: { escapeValue: false },
})

const plan = {
  node_id: 'node-1',
  moves: 2,
  stays: 1,
  items: [
    { kind: 'app', name: 'web', target_node: { id: 'n2', name: 'worker-2' } },
    {
      kind: 'database',
      name: 'pg',
      target_node: { id: 'n2', name: 'worker-2' },
    },
    {
      kind: 'model',
      name: 'llama',
      target_node: null,
      reason: 'models cannot be moved',
    },
  ],
}

describe('DrainNodeDialog plan preview', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('shows where each item goes and why one stays before draining', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) =>
        Promise.resolve({
          ok: true,
          status: 200,
          json: () => Promise.resolve(url.includes('drain-plan') ? plan : []),
        } as unknown as Response),
      ),
    )
    render(
      <QueryClientProvider client={createTestQueryClient()}>
        <DrainNodeDialog
          node={{ id: 'node-1', name: 'worker-1' } as NodeResource}
          control={{ open: true, hideTrigger: true }}
        />
      </QueryClientProvider>,
    )
    expect(await screen.findByText('2 move, 1 stays')).toBeTruthy()
    expect(screen.getAllByText('worker-2')).toHaveLength(2)
    expect(screen.getByText('models cannot be moved')).toBeTruthy()
    const drain = screen.getByRole('button', { name: 'Drain node' })
    expect((drain as HTMLButtonElement).disabled).toBe(false)
    fireEvent.click(screen.getByRole('button', { name: 'Cancel' }))
  })

  function renderWithPlan(status: number, body: unknown) {
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) => {
        const isPlan = url.includes('drain-plan')
        return Promise.resolve({
          ok: !isPlan || status === 200,
          status: isPlan ? status : 200,
          json: () => Promise.resolve(isPlan ? body : []),
        } as unknown as Response)
      }),
    )
    render(
      <QueryClientProvider client={createTestQueryClient()}>
        <DrainNodeDialog
          node={{ id: 'node-1', name: 'worker-1' } as NodeResource}
          control={{ open: true, hideTrigger: true }}
        />
      </QueryClientProvider>,
    )
  }

  it('shows a drain already running instead of offering a second one', async () => {
    const running = {
      id: 'd1',
      node_id: 'node-1',
      status: 'running',
      blocked: [],
      moves: [],
      started_at: '2026-01-01T00:00:00Z',
      updated_at: '2026-01-01T00:00:00Z',
    }
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) => {
        let body: unknown = []
        if (url.includes('drain-plan')) body = plan
        else if (url.endsWith('/drains')) body = [running]
        else if (url.includes('/node-drains/')) body = running
        return Promise.resolve({
          ok: true,
          status: 200,
          json: () => Promise.resolve(body),
        } as unknown as Response)
      }),
    )
    render(
      <QueryClientProvider client={createTestQueryClient()}>
        <DrainNodeDialog
          node={{ id: 'node-1', name: 'worker-1' } as NodeResource}
          control={{ open: true, hideTrigger: true }}
        />
      </QueryClientProvider>,
    )
    expect(await screen.findByText(nodesEn.drain.status.running)).toBeTruthy()
    expect(screen.queryByRole('button', { name: 'Drain node' })).toBeNull()
  })

  it('offers only cordon when nothing can move', async () => {
    renderWithPlan(200, { ...plan, moves: 0, items: [plan.items[2]] })
    expect(
      await screen.findByRole('button', { name: 'Cordon only' }),
    ).toBeTruthy()
    expect(screen.queryByRole('button', { name: 'Drain node' })).toBeNull()
  })

  it('shows Retry and blocks the drain when the plan fails', async () => {
    renderWithPlan(500, { error: 'boom' })
    expect(await screen.findByRole('button', { name: 'Retry' })).toBeTruthy()
    const drain = screen.getByRole('button', { name: 'Drain node' })
    expect((drain as HTMLButtonElement).disabled).toBe(true)
  })
})
