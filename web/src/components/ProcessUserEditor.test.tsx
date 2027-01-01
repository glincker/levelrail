import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { ProcessUserEditor } from './ProcessUserEditor'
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

const app = { name: 'web', working_dir: '/app' } as unknown as AppDetail

describe('ProcessUserEditor', () => {
  beforeEach(() => {
    mutate.mockClear()
  })

  it('warns for root and clears an emptied field', async () => {
    const user = userEvent.setup()
    render(<ProcessUserEditor app={app} />, { wrapper: AllI18n })
    await user.type(screen.getByLabelText('User'), '0:0')
    expect(screen.getByRole('alert')).toBeInTheDocument()
    await user.clear(screen.getByLabelText('Working directory'))
    await user.click(screen.getByRole('button', { name: 'Save' }))
    expect(mutate.mock.calls[0]?.[0]).toEqual({
      name: 'web',
      user: '0:0',
      working_dir: '',
    })
  })
})
