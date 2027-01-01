import { fireEvent, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import GitStep from './GitStep'

const refetch = vi.hoisted(() => vi.fn())

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: React.ReactNode }) => <a>{children}</a>,
}))
vi.mock('./onboardingContext', () => ({
  useOnboardingFlow: () => ({ goTo: vi.fn() }),
}))
vi.mock('../BrandLogoBadge', () => ({ BrandTile: () => null }))
vi.mock('../../queries/gitAccounts', () => ({
  useGitAccounts: () => ({
    accounts: [],
    isLoading: false,
    isError: false,
    readError: new Error('boom'),
    refetch,
  }),
}))

describe('GitStep', () => {
  it('offers a retry when accounts could not be read', () => {
    renderWithQueryI18n(<GitStep />)
    fireEvent.click(screen.getByRole('button', { name: 'Retry' }))
    expect(refetch).toHaveBeenCalledOnce()
  })
})
