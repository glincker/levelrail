import { fireEvent, render, screen } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import commonEn from '../locales/en/common.json'
import liftMoveEn from '../locales/en/liftMove.json'
import { createTestQueryClient } from '@/test/testQueryClient'
import type { NodeMove } from '../types/nodeMoves'
import { MoveFailedActions } from './MoveFailedActions'

void i18next.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['liftMove', 'common'],
  defaultNS: 'liftMove',
  resources: { en: { liftMove: liftMoveEn, common: commonEn } },
  interpolation: { escapeValue: false },
})

const move: NodeMove = {
  id: 'mv_1',
  kind: 'app',
  resource: 'web',
  from_node_id: 'local-1',
  to_node_id: 'node-1',
  stateful: false,
  volumes: [],
  phase: 'verify',
  status: 'failed',
  steps: [],
  started_at: '2026-01-01T00:00:00Z',
  updated_at: '2026-01-01T00:00:00Z',
}

function setup(over: Partial<NodeMove> = {}) {
  const calls: string[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn((input: string, init?: RequestInit) => {
      calls.push(`${init?.method ?? 'GET'} ${input}`)
      return Promise.resolve({
        ok: true,
        status: 200,
        json: () => Promise.resolve({ name: 'web' }),
      } as unknown as Response)
    }),
  )
  const onRetry = vi.fn()
  render(
    <QueryClientProvider client={createTestQueryClient()}>
      <MoveFailedActions
        move={{ ...move, ...over }}
        onRetry={onRetry}
        retrying={false}
      />
    </QueryClientProvider>,
  )
  return { calls, onRetry }
}

describe('MoveFailedActions', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('retries the move and says the old data is kept', () => {
    const { onRetry } = setup()
    expect(screen.getByText(/old server is kept/)).toBeVisible()
    fireEvent.click(screen.getByRole('button', { name: 'Retry move' }))
    expect(onRetry).toHaveBeenCalledOnce()
  })

  it('puts placement back before starting after a failed move', async () => {
    const { calls } = setup()
    fireEvent.click(
      screen.getByRole('button', { name: 'Start on the old server' }),
    )
    expect(await screen.findByText(/Starting on the old server/)).toBeVisible()
    expect(calls).toEqual([
      'PUT /api/v1/apps/web/node',
      'POST /api/v1/apps/web/start',
    ])
  })

  it('only starts after a rollback', async () => {
    const { calls } = setup({ status: 'rolled_back' })
    fireEvent.click(
      screen.getByRole('button', { name: 'Start on the old server' }),
    )
    expect(await screen.findByText(/Starting on the old server/)).toBeVisible()
    expect(calls).toEqual(['POST /api/v1/apps/web/start'])
  })
})
