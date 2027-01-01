import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { StartCommandEditor } from './StartCommandEditor'
import type { AppDetail } from '../types/appDetail'
import { AllI18n } from '@/test/allI18n'

const mutate = vi.fn()

vi.mock('../queries/apps', () => ({
  useUpdateApp: () => ({ mutate, isPending: false, isError: false }),
}))
vi.mock('../hooks/useUnsavedGuard', () => ({ useUnsavedGuard: () => null }))
vi.mock('../hooks/useRestartRequiredToast', () => ({
  useRestartRequiredToast: () => vi.fn(),
}))

const app = { name: 'web', command: ['serve'] } as unknown as AppDetail

describe('StartCommandEditor', () => {
  beforeEach(() => {
    mutate.mockClear()
  })

  it('sends arguments as lists and an emptied list to restore the default', async () => {
    const user = userEvent.setup()
    render(<StartCommandEditor app={app} />, { wrapper: AllI18n })
    await user.click(
      screen.getByRole('button', { name: 'Remove command argument 1' }),
    )
    await user.click(
      screen.getByRole('button', { name: 'Add entrypoint argument' }),
    )
    await user.type(screen.getByLabelText('Entrypoint argument 1'), '/bin/app')
    await user.click(screen.getByRole('button', { name: 'Save' }))
    expect(mutate.mock.calls[0]?.[0]).toEqual({
      name: 'web',
      entrypoint: ['/bin/app'],
      command: [],
    })
  })
})
