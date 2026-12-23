import { cleanup, fireEvent, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { ApiError } from '@/lib/apiError'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import { CloudAccountDetail } from './CloudAccountDetail'

const state = vi.hoisted(() => ({ error: null as Error | null }))
const idle = vi.hoisted(() => () => ({ isPending: false, mutate: vi.fn() }))

vi.mock('@tanstack/react-router', () => ({
  Link: () => null,
  useNavigate: () => vi.fn(),
}))
vi.mock('@/components/shell/PageTemplate', () => ({
  PageTemplate: ({ children }: { children: React.ReactNode }) => children,
}))
vi.mock('../../hooks/useCloudAccountActions', () => ({
  useCloudAccountActions: () => ({ remove: true }),
}))
vi.mock('../../queries/cloudAccounts', () => ({
  useCloudAccount: () => ({
    isSuccess: true,
    data: {
      id: 'a1',
      label: 'prod',
      provider: 'oracle',
      method: 'api_key',
      status: 'active',
      config: {},
    },
  }),
  useCloudAccountRegions: () => ({}),
  useVerifyCloudAccount: idle,
  useProbeCloudAccount: idle,
  useDeleteCloudAccount: () => ({
    ...idle(),
    isError: state.error !== null,
    error: state.error,
    reset: vi.fn(),
  }),
}))
vi.mock('./DoctorPanel', () => ({ DoctorPanel: () => null }))
vi.mock('./OracleReloginCard', () => ({ OracleReloginCard: () => null }))
vi.mock('./CloudSpendCard', () => ({ CloudSpendCard: () => null }))
vi.mock('./CloudProviderMark', () => ({ CloudProviderMark: () => null }))

afterEach(cleanup)

describe('cloud account delete refusals', () => {
  function openDialog(message: string) {
    state.error = new ApiError(409, message)
    renderWithQueryI18n(<CloudAccountDetail id="a1" />)
    fireEvent.click(screen.getByRole('button', { name: 'Delete account' }))
  }

  it('offers no force button while provisions reference the account', () => {
    openDialog('provisions still reference this account, pass force=true')
    expect(screen.getByText(/provisions still reference/)).toBeTruthy()
    expect(screen.queryByRole('button', { name: 'Delete anyway' })).toBeNull()
  })

  it('offers it for a borrowed key', () => {
    openDialog('backup targets nightly still use this account')
    expect(screen.getByRole('button', { name: 'Delete anyway' })).toBeTruthy()
  })
})
