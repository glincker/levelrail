import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { NodesI18n } from '../test/nodesI18n'
import { NodeFailureCard } from './NodeFailureCard'

const mutate = vi.fn()

vi.mock('../queries/nodeFailure', () => ({
  useNodeFailure: () => ({
    isPending: false,
    isError: false,
    data: {
      node_id: 'n1',
      mode: 'off',
      grace_seconds: 120,
      phase: '',
      silent_seconds: 0,
      grace_remaining_seconds: 0,
      consequences: [],
      policy: { node_id: 'n1', mode: '', grace_seconds: 0 },
    },
  }),
  useSetNodeFailurePolicy: () => ({ mutate, isPending: false }),
  useMarkNodeLost: () => ({ reset: vi.fn(), isPending: false, isError: false }),
  useResolveNodeFailure: () => ({ mutate: vi.fn(), isPending: false }),
}))
vi.mock('./NodeFailureTimeline', () => ({ NodeFailureTimeline: () => null }))

describe('NodeFailureCard', () => {
  it('says nothing moves when the policy is off and saves the change', async () => {
    render(<NodeFailureCard nodeId="n1" />, { wrapper: NodesI18n })
    expect(
      screen.getByText('If this server dies, nothing moves by itself.'),
    ).toBeInTheDocument()
    await userEvent.click(
      screen.getByRole('button', {
        name: 'Move stateless apps automatically',
      }),
    )
    expect(mutate).toHaveBeenCalledWith(
      { mode: 'auto', grace_seconds: 0 },
      expect.anything(),
    )
  })
})
