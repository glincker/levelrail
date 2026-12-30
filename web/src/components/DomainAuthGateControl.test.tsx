import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '../test/allI18n'
import { DomainAuthGateControl } from './DomainAuthGateControl'

const clear = vi.fn()
const refetch = vi.fn()
const loaded = {
  isLoading: false,
  data: {
    configured: true,
    enabled: true,
    provider: 'external',
    auth_url: 'http://auth:9091',
  },
}
const query = vi.hoisted(() => ({ current: {} }))
const idle = { isPending: false, isError: false, error: null }

vi.mock('../queries/domainAuthGate', () => ({
  useDomainAuthGate: () => query.current,
  useSetDomainAuthGate: () => ({ mutate: vi.fn(), ...idle }),
  useClearDomainAuthGate: () => ({ mutate: clear, ...idle }),
  useRevokeAuthGateSessions: () => ({ mutate: vi.fn(), ...idle }),
}))
vi.mock('../queries/appLoginGate', () => ({
  useAppLoginGate: () => ({ data: undefined }),
}))
vi.mock('../hooks/useBrand', () => ({
  useBrand: () => ({ Name: 'Levelrail' }),
}))
vi.mock('./LoadError', () => ({
  LoadError: ({ onRetry }: { onRetry: () => void }) => (
    <button type="button" onClick={onRetry}>
      Retry
    </button>
  ),
}))
vi.mock('./domains/EnforcementGate', () => ({
  EnforcedBadge: () => null,
  EnforcementNote: () => null,
}))

beforeEach(() => {
  query.current = loaded
})

describe('DomainAuthGateControl removal', () => {
  it('names the domain and removes only after confirming', async () => {
    render(<DomainAuthGateControl appName="web" domain="a.example.com" />, {
      wrapper: AllI18n,
    })
    await userEvent.click(screen.getByRole('button', { name: 'Manage' }))
    await userEvent.click(
      screen.getByRole('button', { name: /^remove( auth gate| gate)?$/i }),
    )
    expect(
      await screen.findByText('Remove the sign-in gate from a.example.com?'),
    ).toBeInTheDocument()
    expect(clear).not.toHaveBeenCalled()

    await userEvent.click(screen.getByRole('button', { name: 'Make public' }))
    expect(clear).toHaveBeenCalledTimes(1)
  })
})

describe('DomainAuthGateControl failed load', () => {
  it('offers a retry and never reports the domain as open', async () => {
    query.current = { isLoading: false, error: new Error('boom'), refetch }
    render(<DomainAuthGateControl appName="web" domain="a.example.com" />, {
      wrapper: AllI18n,
    })
    expect(screen.queryByText('No auth gate')).not.toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Retry' }))
    expect(refetch).toHaveBeenCalledTimes(1)
  })
})
