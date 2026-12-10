import { renderHook } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { toast } from '@/components/ui/toast'
import { useRedeployApp } from './useRedeployApp'

let failure = new Error('')

vi.mock('@/components/ui/toast', () => ({
  toast: { add: vi.fn() },
  toastAction: vi.fn(),
}))
vi.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (key: string) => key }),
}))
vi.mock('../queries/deploys', () => ({
  isPendingApproval: () => false,
  useTriggerDeploy: () => ({
    isPending: false,
    mutate: (_: unknown, o: { onError: (e: Error) => void }) =>
      o.onError(failure),
  }),
}))

function redeploy(message: string) {
  failure = new Error(message)
  renderHook(() => useRedeployApp('web', 'img:1')).result.current.redeploy()
}

describe('useRedeployApp errors', () => {
  beforeEach(() => vi.mocked(toast.add).mockClear())

  it('shows a migration refusal as a titled summary of its findings', () => {
    redeploy(
      'the migration safety check blocked this deploy. [high] drop_column users.email: drops data\n  safer: expand first',
    )
    expect(toast.add).toHaveBeenCalledWith({
      title: 'blockedTitle',
      description: 'users.email: drops data expand first',
      type: 'error',
    })
  })

  it('shows any other error as is', () => {
    redeploy('a deploy for this app is already running')
    expect(toast.add).toHaveBeenCalledWith({
      title: 'a deploy for this app is already running',
      type: 'error',
    })
  })
})
