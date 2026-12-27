import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { AllI18n } from '../test/allI18n'
import { DomainBasicAuthControl } from './DomainBasicAuthControl'

const clear = vi.fn()

vi.mock('../queries/domainBasicAuth', () => ({
  useDomainBasicAuth: () => ({
    isLoading: false,
    data: { enabled: true, username: 'op', has_password: true },
  }),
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

vi.mock('./domains/EnforcementGate', () => ({
  EnforcedBadge: () => null,
  EnforcementNote: () => null,
}))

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
