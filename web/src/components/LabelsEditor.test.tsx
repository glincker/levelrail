import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { LabelsEditor } from './LabelsEditor'
import type { AppDetail } from '../types/appDetail'
import { AllI18n } from '@/test/allI18n'

const mutate = vi.fn((_body: unknown, opts?: { onSuccess?: () => void }) =>
  opts?.onSuccess?.(),
)
const notify = vi.fn()
const guard = vi.hoisted(() => vi.fn<(dirty: boolean) => null>(() => null))

vi.mock('../queries/apps', () => ({
  useUpdateApp: () => ({ mutate, isPending: false, isError: false }),
}))
vi.mock('../hooks/useUnsavedGuard', () => ({ useUnsavedGuard: guard }))
vi.mock('../hooks/useRestartRequiredToast', () => ({
  useRestartRequiredToast: () => notify,
}))

const app = { name: 'web', labels: { team: 'a' } } as unknown as AppDetail

describe('LabelsEditor', () => {
  beforeEach(() => {
    mutate.mockClear()
    notify.mockClear()
  })

  it('guards edits, then says a restart is needed after saving', async () => {
    const user = userEvent.setup()
    render(<LabelsEditor app={app} />, { wrapper: AllI18n })
    expect(guard).toHaveBeenLastCalledWith(false)

    await user.type(screen.getByLabelText('Label value'), 'b')
    expect(guard).toHaveBeenLastCalledWith(true)

    await user.click(screen.getByRole('button', { name: 'Save labels' }))
    expect(notify).toHaveBeenCalledWith('web', 'Labels saved.')
    expect(guard).toHaveBeenLastCalledWith(false)
  })
})
