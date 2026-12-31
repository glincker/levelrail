import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '../test/allI18n'
import { DomainBasicAuthControl } from './DomainBasicAuthControl'

const clear = vi.fn()
const refetch = vi.fn()
const loaded = {
  isLoading: false,
  data: { enabled: true, username: 'op', has_password: true },
}
const query = vi.hoisted(() => ({ current: {} }))

vi.mock('../queries/domainBasicAuth', () => ({
  useDomainBasicAuth: () => query.current,
  useSetDomainBasicAuth: () => ({
    mutate: vi.fn(),
    isPending: false,
    isError: false,
    error: null,
  }),
  useClearDomainBasicAuth: () => ({
    mutate: clear,
    isPending: false,
    isError: false,
    error: null,
  }),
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

describe('DomainBasicAuthControl removal', () => {
  it('names the domain and removes only after confirming', async () => {
    render(<DomainBasicAuthControl appName="web" domain="a.example.com" />, {
      wrapper: AllI18n,
    })
    await userEvent.click(screen.getByRole('button', { name: 'Manage' }))
    await userEvent.click(
      screen.getByRole('button', { name: 'Remove protection' }),
    )
    expect(
      await screen.findByText('Remove basic auth from a.example.com?'),
    ).toBeInTheDocument()
    expect(clear).not.toHaveBeenCalled()

    await userEvent.click(screen.getByRole('button', { name: 'Make public' }))
    expect(clear).toHaveBeenCalledTimes(1)
  })
})

describe('DomainBasicAuthControl failed load', () => {
  it('offers a retry and never reports the domain as open', async () => {
    query.current = { isLoading: false, error: new Error('boom'), refetch }
    render(<DomainBasicAuthControl appName="web" domain="a.example.com" />, {
      wrapper: AllI18n,
    })
    expect(screen.queryByText('Not protected')).not.toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Retry' }))
    expect(refetch).toHaveBeenCalledTimes(1)
  })
})
