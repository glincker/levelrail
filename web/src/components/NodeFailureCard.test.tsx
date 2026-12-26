import { cleanup, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { NodesI18n } from '../test/nodesI18n'
import { NodeFailureCard } from './NodeFailureCard'

const mutate = vi.fn()
const state = vi.fn<() => { phase: string; unreachable_at?: string }>()

vi.mock('@tanstack/react-router', () => ({
  Link: ({
    to,
    search,
    children,
  }: {
    to: string
    search: Record<string, string>
    children: React.ReactNode
  }) => (
    <a href={`${to}?${new URLSearchParams(search).toString()}`}>{children}</a>
  ),
}))

vi.mock('../queries/nodeFailure', () => ({
  useNodeFailure: () => ({
    isPending: false,
    isError: false,
    data: {
      node_id: 'n1',
      mode: 'off',
      grace_seconds: 120,
      silent_seconds: 0,
      grace_remaining_seconds: 0,
      consequences: [],
      policy: { node_id: 'n1', mode: '', grace_seconds: 0 },
      ...state(),
    },
  }),
  useSetNodeFailurePolicy: () => ({ mutate, isPending: false }),
  useMarkNodeLost: () => ({ reset: vi.fn(), isPending: false, isError: false }),
  useResolveNodeFailure: () => ({ mutate: vi.fn(), isPending: false }),
}))
vi.mock('./NodeFailureTimeline', () => ({ NodeFailureTimeline: () => null }))

describe('NodeFailureCard', () => {
  afterEach(cleanup)

  it('says nothing moves when the policy is off and saves the change', async () => {
    state.mockReturnValue({ phase: '' })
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

  it('links to outage recovery from the time the server was lost', () => {
    state.mockReturnValue({
      phase: 'unreachable',
      unreachable_at: '2026-01-02T03:04:05Z',
    })
    render(<NodeFailureCard nodeId="n1" />, { wrapper: NodesI18n })
    expect(
      screen.getByRole('link', { name: 'Recover what failed since then' }),
    ).toHaveAttribute(
      'href',
      '/recover?window=custom&since=2026-01-02T03%3A04%3A05Z',
    )
  })

  it('offers no link without the time', () => {
    state.mockReturnValue({ phase: 'unreachable' })
    render(<NodeFailureCard nodeId="n1" />, { wrapper: NodesI18n })
    expect(screen.queryByRole('link')).not.toBeInTheDocument()
  })
})
