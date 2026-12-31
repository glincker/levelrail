import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import { PreviewBudgetEditor } from './PreviewBudgetEditor'

let root = true
vi.mock('../../hooks/useAbilities', () => ({
  useAbilities: () => ({ role: null, can: () => root }),
}))

const mutateAsync = vi.fn(() => Promise.resolve())
vi.mock('../../queries/runtimeSettings', () => ({
  useRuntimeSettings: () => ({
    data: {
      settings: [
        { key: 'preview.budget_memory_mib', value: 0 },
        { key: 'preview.budget_cpu_millis', value: 500 },
      ],
    },
  }),
  useSetRuntimeSetting: () => ({ mutateAsync, isPending: false }),
}))

describe('PreviewBudgetEditor', () => {
  afterEach(() => {
    root = true
    mutateAsync.mockClear()
  })

  it('saves only the changed budget', async () => {
    const user = userEvent.setup()
    renderWithQueryI18n(<PreviewBudgetEditor />)
    await user.click(
      await screen.findByRole('button', { name: 'Edit budgets' }),
    )
    const memory = screen.getByLabelText('Memory budget (MiB)')
    await user.clear(memory)
    await user.type(memory, '2048')
    await user.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => {
      expect(mutateAsync).toHaveBeenCalledTimes(1)
    })
    expect(mutateAsync).toHaveBeenCalledWith({
      key: 'preview.budget_memory_mib',
      value: '2048',
    })
  })

  it('moves focus into the form and back', async () => {
    const user = userEvent.setup()
    renderWithQueryI18n(<PreviewBudgetEditor />)
    await user.click(
      await screen.findByRole('button', { name: 'Edit budgets' }),
    )
    expect(screen.getByLabelText('Memory budget (MiB)')).toHaveFocus()
    await user.click(screen.getByRole('button', { name: 'Cancel' }))
    expect(screen.getByRole('button', { name: 'Edit budgets' })).toHaveFocus()
  })

  it('is hidden without root', () => {
    root = false
    renderWithQueryI18n(<PreviewBudgetEditor />)
    expect(screen.queryByRole('button')).not.toBeInTheDocument()
  })
})
