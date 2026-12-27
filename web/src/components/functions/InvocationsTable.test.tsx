import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { NewSurfacesProviders } from '../../test/NewSurfacesProviders'
import { InvocationsTable } from './InvocationsTable'

const row = (id: string, status: number) => ({
  id,
  time: '2026-01-01T00:00:00Z',
  method: 'GET',
  path: `/${id}`,
  status,
  duration_ms: 1,
  cold_start: false,
  bytes_in: 0,
  bytes_out: 0,
  replayable: false,
  logs_from: '',
  logs_to: '',
})

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: React.ReactNode }) => <a>{children}</a>,
}))
vi.mock('../../queries/functionInvocations', () => ({
  useFunctionInvocations: () => ({
    isPending: false,
    isError: false,
    data: {
      capture: false,
      invocations: [row('fine', 200), row('broken', 502)],
    },
  }),
  useReplayInvocation: () => ({ isPending: false, mutate: vi.fn() }),
  useSetCapture: () => ({ isPending: false, mutate: vi.fn() }),
}))

describe('InvocationsTable', () => {
  it('narrows the list to failed calls', async () => {
    render(
      <NewSurfacesProviders>
        <InvocationsTable name="fn" />
      </NewSurfacesProviders>,
    )
    fireEvent.click(await screen.findByRole('button', { name: 'Errors (1)' }))
    expect(screen.queryByText(/\/fine/)).toBeNull()
    expect(screen.getAllByText(/\/broken/).length).toBeGreaterThan(0)
  })
})
