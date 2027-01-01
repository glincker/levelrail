import type { CostMonthly } from '../../queries/costMonthly'
import { fireEvent, screen } from '@testing-library/react'
import { expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { CostMonthlyTable } from './CostMonthlyTable'

const report = vi.hoisted(() =>
  vi.fn<(month: string) => { data: CostMonthly }>(),
)
vi.mock('../../queries/costMonthly', async (original) => ({
  ...(await original<typeof import('../../queries/costMonthly')>()),
  useCostMonthly: (month: string, enabled = true) =>
    enabled ? report(month) : {},
}))

function setup(currency = 'USD', id = 'orders') {
  report.mockImplementation((month: string) => {
    const prior = month === '2023-12'
    const total = prior ? 10 : 15
    return {
      data: {
        month,
        currency: prior ? currency : 'USD',
        total,
        projects: [
          {
            project_id: prior ? id : 'orders',
            project: prior ? 'Old name' : 'Orders',
            total,
            apps: [{ kind: 'app', name: 'api', total }],
          },
        ],
      },
    }
  })
  renderWithQueryI18n(<CostMonthlyTable />)
  fireEvent.change(screen.getByLabelText('Month'), {
    target: { value: '2024-01' },
  })
  return screen.getByRole('button', { name: 'Compare with 2023-12' })
}

it('loads history on demand and matches renamed projects by ID', () => {
  const button = setup()
  expect(report).not.toHaveBeenCalledWith('2023-12')
  fireEvent.click(button)
  expect(screen.getAllByText('+$5.00')).toHaveLength(2)
  fireEvent.click(screen.getByRole('button', { name: 'Orders' }))
  expect(screen.queryByText('api')).toBeNull()
  expect(screen.getAllByText('+$5.00')).toHaveLength(2)
  fireEvent.click(button)
  expect(screen.queryByText('+$5.00')).toBeNull()
})
it('keeps the selected report visible without comparing incompatible currencies', () => {
  fireEvent.click(setup('EUR'))
  expect(screen.getByText('No previous period to compare')).toBeVisible()
  expect(screen.queryByText('+$5.00')).toBeNull()
  expect(screen.getByText('api')).toBeVisible()
})
it('does not invent a zero baseline for a new project', () => {
  fireEvent.click(setup('USD', 'other'))
  expect(screen.getAllByText('+$5.00')).toHaveLength(1)
  expect(screen.getByText('-')).toBeInTheDocument()
})
