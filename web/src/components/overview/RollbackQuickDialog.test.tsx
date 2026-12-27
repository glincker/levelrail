import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import RollbackQuickDialog from './RollbackQuickDialog'
import type { DeployAttempt } from '../../types/deployAttempt'

const h = vi.hoisted(() => ({ mutateAsync: vi.fn(), toastAdd: vi.fn() }))

vi.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (k: string) => k }),
}))
vi.mock('@tanstack/react-router', () => ({ useNavigate: () => vi.fn() }))
vi.mock('@/components/ui/toast', () => ({
  toast: { add: h.toastAdd },
  toastAction: () => undefined,
}))
vi.mock('../../queries/deploys', () => ({
  isPendingApproval: () => false,
  useTriggerDeploy: () => ({ isPending: false, mutateAsync: vi.fn() }),
}))
vi.mock('../../queries/deployControl', () => ({
  useRollbackToDeploy: () => ({
    isPending: false,
    mutateAsync: h.mutateAsync,
  }),
}))
vi.mock('../../queries/apps', () => ({ useApp: () => ({ data: undefined }) }))
vi.mock('../../queries/environments', () => ({
  useProtectedEnvironment: () => undefined,
}))
vi.mock('../RollbackImpactPanel', () => ({ RollbackImpactPanel: () => null }))

const attempt: DeployAttempt = {
  id: 'dep_old',
  service_name: 'web',
  image: 'web:1',
  image_digest: 'sha256:abc',
  status: 'succeeded',
  started_at: '2026-09-24T10:00:00Z',
}

describe('RollbackQuickDialog', () => {
  it('stays mounted until the rollback settles, so the result is reported', async () => {
    let settle: (result: object) => void = () => {}
    h.mutateAsync.mockReturnValue(
      new Promise((resolve) => {
        settle = resolve
      }),
    )
    const onClose = vi.fn()
    const user = userEvent.setup()
    render(
      <RollbackQuickDialog appName="web" attempt={attempt} onClose={onClose} />,
    )
    await user.click(
      screen.getByRole('button', { name: 'rollbackConfirm.confirm' }),
    )
    expect(onClose).not.toHaveBeenCalled()
    settle({})
    await waitFor(() => expect(onClose).toHaveBeenCalledTimes(1))
    expect(h.toastAdd).toHaveBeenCalledTimes(1)
  })
})
