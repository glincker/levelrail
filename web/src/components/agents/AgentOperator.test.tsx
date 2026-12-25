import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderInRouter } from '@/test/renderInRouter'
import { AgentBudgetControl } from './AgentBudgetControl'
import { AgentTimeline } from './AgentTimeline'
import { heldTarget, isAgentHeld, undoLink } from '../../lib/agentOperator'
import type { DeployApprovalResource } from '../../types/deployApproval'

const budget = {
  max_deploys_per_day: 5,
  max_deletes_per_day: 1,
  used_deploys: 2,
  used_deletes: 0,
  day: '2026-12-11',
  resets_at: '2026-12-12T00:00:00Z',
  on_exceed: 'refuse',
}

function json(body: unknown) {
  return Promise.resolve(new Response(JSON.stringify(body)))
}

afterEach(() => vi.unstubAllGlobals())

describe('agent budget on_exceed', () => {
  it('saves the hold choice', async () => {
    const calls: { method: string; body: string }[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((_url: string, init?: RequestInit) => {
        calls.push({
          method: init?.method ?? 'GET',
          body: typeof init?.body === 'string' ? init.body : '',
        })
        return json(budget)
      }),
    )
    await renderInRouter(<AgentBudgetControl agentId="agt_1" />)
    const select = await screen.findByLabelText('When a cap is hit')
    await userEvent.selectOptions(select, 'hold')
    expect(screen.getByText(/waits in Approvals/)).toBeTruthy()
    await userEvent.click(screen.getByRole('button', { name: 'Save caps' }))
    await waitFor(() =>
      expect(calls.some((c) => c.method === 'PUT')).toBe(true),
    )
    const put = calls.find((c) => c.method === 'PUT')
    expect(JSON.parse(put?.body ?? '{}')).toMatchObject({ on_exceed: 'hold' })
  })
})

describe('agent timeline undo', () => {
  it('shows an undo link only for rows that carry one', async () => {
    const row = {
      actor_type: 'token',
      actor_id: 't',
      actor_name: 'a',
      ability: 'deploy',
      remote_addr: '',
      client_kind: 'api',
      status_code: 200,
    }
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        json([
          {
            ...row,
            id: '1',
            method: 'POST',
            path: '/api/v1/apps/web/deploys',
            created_at: '2026-12-11T10:00:00Z',
            risk: 'deploy',
            undo: {
              kind: 'rollback',
              method: 'POST',
              path: '/api/v1/apps/web/deploys/d1/rollback',
              target_id: 'd1',
            },
          },
          {
            ...row,
            id: '2',
            method: 'DELETE',
            path: '/api/v1/apps/old',
            created_at: '2026-12-11T09:00:00Z',
            risk: 'delete',
          },
        ]),
      ),
    )
    await renderInRouter(<AgentTimeline agentId="agt_1" name="Builder" />)
    const link = await screen.findByRole('link', { name: /Roll back/ })
    expect(link.getAttribute('href')).toBe('/apps/web')
    expect(screen.getAllByRole('link')).toHaveLength(1)
    expect(screen.getByText('Delete')).toBeTruthy()
  })
})

describe('agent operator helpers', () => {
  it('maps undo kinds and detects held approvals', () => {
    expect(undoLink(undefined)).toBeNull()
    expect(undoLink({ kind: 'restore', method: 'POST', path: '/x' })).toEqual({
      to: '/apps',
    })
    const a = {
      requested_by_type: 'token',
      held_agent_id: 'agt_1',
      held_method: 'POST',
      held_path: '/api/v1/apps/web/deploys',
    } as DeployApprovalResource
    expect(isAgentHeld(a)).toBe(true)
    expect(isAgentHeld({ ...a, held_agent_id: undefined })).toBe(false)
  })

  it.each([
    ['/apps/web/deploys', { path: '/apps/web/deploys' }],
    ['/r/commits?provider=github', { path: '/r/commits', provider: 'github' }],
    [
      '/r/commits?connection=default&provider=gitlab',
      { path: '/r/commits', provider: 'gitlab', connection: null },
    ],
    [
      '/r/commits?connection=gc_2&provider=gitlab',
      { path: '/r/commits', provider: 'gitlab', connection: 'gc_2' },
    ],
  ])('reads the provider and account of %s', (held_path, want) => {
    expect(heldTarget({ held_path } as DeployApprovalResource)).toEqual(want)
  })
})
