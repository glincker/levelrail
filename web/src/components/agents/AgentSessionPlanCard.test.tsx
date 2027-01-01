import { screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderInRouter } from '@/test/renderInRouter'
import { AgentSessionPlanCard } from './AgentSessionPlanCard'

const PLAN = {
  grouping: 'a guess',
  truncated: false,
  sessions: [
    {
      started_at: '2026-01-01T10:00:00Z',
      ended_at: '2026-01-01T10:05:00Z',
      steps: ['exact', 'restore point', 'none'].map((reversal, i) => ({
        created_at: `2026-01-01T10:0${i}:00Z`,
        method: 'POST',
        path: `/api/v1/apps/web/${i}`,
        reversal,
        command: reversal === 'exact' ? 'apps deploys rollback-to web d1' : '',
      })),
      order: [{ step: 0, covers: [0, 1] }],
      skipped: [{ step: 1, by: 0 }],
      blocked: [{ step: 2, code: 'later_change', reason: 'x' }],
    },
  ],
}

describe('AgentSessionPlanCard', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('shows each kind of reversal and only reads', async () => {
    const fetchMock = vi.fn<
      (url: string, init?: RequestInit) => Promise<Response>
    >(() =>
      Promise.resolve(new Response(JSON.stringify(PLAN), { status: 200 })),
    )
    vi.stubGlobal('fetch', fetchMock)
    await renderInRouter(<AgentSessionPlanCard agentId="agt_1" cli="lr" />)
    expect(await screen.findByText('Exact')).toBeInTheDocument()
    expect(screen.getByText('Restore point')).toBeInTheDocument()
    expect(screen.getByText('No way back')).toBeInTheDocument()
    expect(
      screen.getByText('lr apps deploys rollback-to web d1'),
    ).toBeInTheDocument()
    expect(screen.getByText('Covered by step 1 above')).toBeInTheDocument()
    expect(screen.getByText(/changed again afterwards/i)).toBeInTheDocument()
    expect(screen.getByText(/grouping is a guess/i)).toBeInTheDocument()
    expect(
      fetchMock.mock.calls.every(
        ([, init]) => (init?.method ?? 'GET') === 'GET',
      ),
    ).toBe(true)
  })
})
