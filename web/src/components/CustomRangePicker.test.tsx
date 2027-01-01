import { fireEvent, render, screen } from '@testing-library/react'
import { expect, it, vi } from 'vitest'
import { AllI18n } from '../test/allI18n'
import { CustomRangePicker } from './CustomRangePicker'

function picker(hour: number, onApply: (from: Date, to: Date) => void) {
  return (
    <AllI18n>
      <CustomRangePicker
        from={new Date(2026, 0, 1, hour)}
        to={new Date(2026, 0, 1, hour + 1)}
        onApply={onApply}
      />
    </AllI18n>
  )
}

it('follows live time until editing, then keeps the other endpoint stable', () => {
  const apply = vi.fn()
  const { rerender } = render(picker(1, apply))
  rerender(picker(3, apply))
  const from = screen.getByLabelText('From')
  expect(from).toHaveValue('2026-01-01T03:00')
  fireEvent.change(from, { target: { value: '2026-01-01T03:30' } })
  rerender(picker(5, apply))
  fireEvent.click(screen.getByRole('button', { name: 'Apply range' }))
  expect(apply).toHaveBeenCalledWith(
    new Date(2026, 0, 1, 3, 30),
    new Date(2026, 0, 1, 4),
  )
})

it('explains reversed and missing dates without submitting them', () => {
  const apply = vi.fn()
  render(picker(1, apply))
  const end = screen.getByLabelText('To')
  fireEvent.change(end, { target: { value: '2026-01-01T00:30' } })
  expect(end).toHaveAccessibleDescription(
    'The end must be later than the start.',
  )
  fireEvent.change(end, { target: { value: '' } })
  expect(end).toHaveAccessibleDescription('Enter a valid local date and time.')
  expect(screen.getByRole('button', { name: 'Apply range' })).toBeDisabled()
  expect(apply).not.toHaveBeenCalled()
})
