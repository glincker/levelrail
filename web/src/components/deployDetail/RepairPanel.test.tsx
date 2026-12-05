import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { DeployDetailI18n } from '../../test/deployDetailI18n'
import type { RepairSession } from '../../types/repair'
import { RepairPanel } from './RepairPanel'

const session: RepairSession = {
  id: 'rep_1',
  app: 'web',
  failed_deploy_id: 'dep_1',
  current_deploy_id: 'dep_1',
  status: 'open',
  rev: 3,
  max_attempts: 3,
  attempts: [],
  proposals: [
    {
      n: 1,
      code: 'MISSING_ENV',
      title: 't',
      label: 'Set API_KEY',
      kind: 'env',
      appliable: true,
      changes: [{ field: 'env.API_KEY', needs_input: true }],
    },
  ],
}

describe('RepairPanel', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('needs the requested value before a proposal can be approved', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(new Response(JSON.stringify({ sessions: [session] }))),
      ),
    )
    render(
      <QueryClientProvider client={new QueryClient()}>
        <DeployDetailI18n>
          <RepairPanel appName="web" deployId="dep_1" />
        </DeployDetailI18n>
      </QueryClientProvider>,
    )
    fireEvent.click(await screen.findByRole('button', { name: 'Review' }))
    const approve = screen.getByRole('button', { name: 'Approve and redeploy' })
    expect(approve).toBeDisabled()
    fireEvent.change(screen.getByLabelText('Value for env.API_KEY'), {
      target: { value: 'v' },
    })
    expect(approve).toBeEnabled()
  })
})
