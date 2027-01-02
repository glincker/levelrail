import { fireEvent, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { AddCostBudget } from './AddCostBudget'

const mutate = vi.hoisted(() => vi.fn())
vi.mock('../../queries/costExplorer', () => ({
  useCreateCostBudget: () => ({ mutate, isPending: false }),
}))
vi.mock('../../queries/projects', () => ({
  useProjectListOptional: () => ({ data: [] }),
}))
vi.mock('../../queries/apps', () => ({
  useAppListOptional: () => ({ data: [] }),
}))

describe('AddCostBudget', () => {
  it('accepts a fractional amount and trims the tag before submission', () => {
    renderWithQueryI18n(<AddCostBudget />)
    const set = (label: string, value: string) =>
      fireEvent.change(screen.getByLabelText(label), { target: { value } })
    set('Name', 'Launch')
    set('Applies to', 'tag')
    set('Tag name', '   ')
    set('Monthly amount', '12.50')
    const submit = screen.getByRole('button', { name: 'Create budget' })
    expect(submit).toBeDisabled()
    set('Tag name', ' staging ')
    expect(submit).toBeEnabled()
    fireEvent.click(submit)
    expect(mutate).toHaveBeenCalledWith(
      expect.objectContaining({ monthly: 12.5, scope_value: 'staging' }),
      expect.anything(),
    )
  })

  it('explains malformed thresholds without silently dropping empty levels', () => {
    renderWithQueryI18n(<AddCostBudget />)
    const field = screen.getByLabelText('Alert at (percent)')
    fireEvent.change(field, { target: { value: '25,,50' } })
    expect(field).toHaveAttribute('aria-invalid', 'true')
    expect(field).toHaveAccessibleDescription(/positive whole percentages/)
  })
})
