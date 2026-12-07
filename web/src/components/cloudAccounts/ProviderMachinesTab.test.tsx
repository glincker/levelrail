import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { describe, expect, it, vi } from 'vitest'
import type { ProviderMachine } from '../../types/providerPool'
import { ProviderMachinesTab } from './ProviderMachinesTab'

const machines: ProviderMachine[] = [
  {
    id: 'm1',
    name: 'vps-one',
    region: 'fra',
    state: 'running',
    raw_state: 'running',
    size: 'kvm2',
    ipv4: '203.0.113.5',
  },
]
const mutate = vi.fn()

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: React.ReactNode }) => <a>{children}</a>,
}))
vi.mock('../../hooks/useCloudAccountActions', () => ({
  useCloudAccountActions: () => ({ view: true, build: true, operate: true }),
}))
vi.mock('../../queries/providerPool', () => ({
  providerPoolKeys: { machines: () => ['m'] },
  useProviderMachines: () => ({
    isPending: false,
    isError: false,
    data: { machines, fetched_at: '2026-01-01T00:00:00Z', cached: false },
  }),
  useRefreshProviderMachines: () => ({
    mutate,
    isPending: false,
    isError: false,
  }),
  useProviderMachinePower: () => ({
    mutate,
    reset: vi.fn(),
    isPending: false,
    isError: false,
  }),
  useAdoptMachines: () => ({
    mutate,
    reset: vi.fn(),
    isPending: false,
    isError: false,
  }),
  useCancelAdoption: () => ({ mutate, isPending: false }),
  useAdoptionJob: () => ({ data: undefined }),
}))

describe('ProviderMachinesTab', () => {
  it('lists machines and asks for the host key before adopting', async () => {
    render(
      <QueryClientProvider client={new QueryClient()}>
        <ProviderMachinesTab accountId="a1" />
      </QueryClientProvider>,
    )
    expect(screen.getByText('vps-one')).toBeInTheDocument()
    await userEvent.click(
      screen.getByRole('button', { name: 'machines.addAsNode' }),
    )
    expect(screen.getByText('adopt.stepHostKey')).toBeInTheDocument()
    expect(
      screen.getByRole('button', { name: 'adopt.scan' }),
    ).toBeInTheDocument()
    expect(mutate).not.toHaveBeenCalled()
  })
})
