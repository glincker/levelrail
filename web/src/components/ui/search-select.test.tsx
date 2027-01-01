import { fireEvent, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { SearchSelect } from './search-select'

const options = [
  { value: 'paris', label: 'Paris', group: 'eu' },
  { value: 'berlin', label: 'Berlin', group: 'eu' },
  { value: 'tokyo', label: 'Tokyo', group: 'jp' },
]

function props() {
  return {
    options,
    value: 'berlin',
    onValueChange: vi.fn(),
    searchPlaceholder: 'Find city',
    emptyMessage: 'No cities',
    groupLabels: { eu: 'Europe', jp: 'Japan' },
  }
}

describe('SearchSelect', () => {
  it('opens from the keyboard and keeps the active city across a reorder', async () => {
    const fields = props()
    const { rerender } = render(<SearchSelect {...fields} />)
    fireEvent.keyDown(screen.getByRole('combobox'), { key: 'ArrowDown' })
    const input = await screen.findByRole('searchbox')
    fireEvent.keyDown(input, { key: 'ArrowDown' })
    rerender(<SearchSelect {...fields} options={[...options].reverse()} />)
    expect(input).toHaveAttribute(
      'aria-activedescendant',
      screen.getByRole('option', { name: 'Tokyo' }).id,
    )
    fireEvent.keyDown(input, { key: 'Enter' })
    expect(fields.onValueChange).toHaveBeenCalledWith('tokyo')
  })

  it('filters by translated group and ignores composing or repeated Enter', async () => {
    const fields = props()
    const user = userEvent.setup()
    render(<SearchSelect {...fields} />)
    await user.click(screen.getByRole('combobox'))
    const input = await screen.findByRole('searchbox')
    await user.type(input, 'Japan')
    expect(screen.getAllByRole('option')).toHaveLength(1)
    fireEvent.keyDown(input, { key: 'Enter', isComposing: true })
    fireEvent.keyDown(input, { key: 'Enter', repeat: true })
    expect(fields.onValueChange).not.toHaveBeenCalled()
    fireEvent.keyDown(input, { key: 'Enter' })
    expect(fields.onValueChange).toHaveBeenCalledWith('tokyo')
  })

  it('announces no matches without pointing at a missing option', async () => {
    const fields = props()
    render(<SearchSelect {...fields} />)
    fireEvent.click(screen.getByRole('combobox'))
    const input = await screen.findByRole('searchbox')
    fireEvent.change(input, { target: { value: 'xyz123' } })
    fireEvent.keyDown(input, { key: 'PageDown' })
    fireEvent.keyDown(input, { key: 'Enter' })
    expect(screen.getByRole('status')).toHaveTextContent('No cities')
    expect(input).not.toHaveAttribute('aria-activedescendant')
    expect(fields.onValueChange).not.toHaveBeenCalled()
  })
})
