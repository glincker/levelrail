import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { InlineEdit } from './inline-edit'

describe('InlineEdit', () => {
  it('saves on Enter', async () => {
    const onSave = vi.fn().mockResolvedValue(undefined)
    render(<InlineEdit value="web" label="Rename" onSave={onSave} />)
    await userEvent.click(screen.getByRole('button', { name: 'Rename' }))
    await userEvent.keyboard('{Control>}a{/Control}api{Enter}')
    expect(onSave).toHaveBeenCalledWith('api')
  })
  it('cancels on Escape', async () => {
    const onSave = vi.fn()
    render(<InlineEdit value="web" label="Rename" onSave={onSave} />)
    await userEvent.click(screen.getByRole('button', { name: 'Rename' }))
    await userEvent.keyboard('x{Escape}')
    expect(onSave).not.toHaveBeenCalled()
    expect(screen.getByRole('button', { name: 'Rename' })).toBeTruthy()
  })
})
