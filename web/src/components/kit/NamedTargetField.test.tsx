import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { NamedTargetField } from './NamedTargetField'

const options = [{ value: 'p1', label: 'Website' }]

function field(props: { options: typeof options | null; value: string }) {
  const onChange = vi.fn()
  render(
    <NamedTargetField
      aria-label="Target"
      placeholder="Pick one"
      onChange={onChange}
      {...props}
    />,
  )
  return onChange
}

describe('NamedTargetField', () => {
  it('picks by name and sends the id', () => {
    const onChange = field({ options, value: '' })
    fireEvent.change(screen.getByRole('combobox', { name: 'Target' }), {
      target: { value: 'p1' },
    })
    expect(onChange).toHaveBeenCalledWith('p1')
  })

  it('keeps a stored id that is not in the list', () => {
    field({ options, value: 'gone' })
    expect(screen.getByRole('option', { name: 'gone' })).toBeTruthy()
  })

  it('falls back to an input when the list cannot be read', () => {
    field({ options: null, value: 'p9' })
    expect(screen.getByRole('textbox', { name: 'Target' })).toBeTruthy()
  })
})
