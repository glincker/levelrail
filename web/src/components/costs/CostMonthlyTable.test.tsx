import { fireEvent, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { CostMonthlyTable } from './CostMonthlyTable'

const refetch = vi.hoisted(() => vi.fn())
vi.mock('../../queries/costMonthly', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../queries/costMonthly')>()),
  useCostMonthly: () => ({ isError: true, refetch }),
}))

describe('CostMonthlyTable', () => {
  it('navigates across a year boundary and exports the selected month', () => {
    renderWithQueryI18n(<CostMonthlyTable />)
    const month = screen.getByLabelText('Month')
    fireEvent.change(month, { target: { value: '2024-01' } })
    fireEvent.click(screen.getByRole('button', { name: 'Previous month' }))
    expect(month).toHaveValue('2023-12')
    expect(screen.getByRole('link', { name: 'Download CSV' })).toHaveAttribute(
      'href',
      expect.stringContaining('month=2023-12'),
    )
    fireEvent.click(screen.getByRole('button', { name: 'Try again' }))
    expect(refetch).toHaveBeenCalledTimes(1)
  })

  it('prevents exporting a stale report while the month is invalid', () => {
    renderWithQueryI18n(<CostMonthlyTable />)
    fireEvent.change(screen.getByLabelText('Month'), {
      target: { value: '9999-12' },
    })
    expect(screen.getByRole('alert')).toHaveTextContent('Choose a valid month')
    expect(screen.queryByRole('link', { name: 'Download CSV' })).toBeNull()
  })
})
