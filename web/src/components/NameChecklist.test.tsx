import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { NameChecklist } from './NameChecklist'
import { renderWithQueryI18n } from '@/test/renderWithQuery'

describe('NameChecklist', () => {
  it('keeps a saved name that no longer exists and marks it', async () => {
    const user = userEvent.setup()
    const onChange = vi.fn()
    renderWithQueryI18n(
      <NameChecklist
        id="apps"
        label="Apps"
        options={['web']}
        value={['gone']}
        onChange={onChange}
      />,
    )
    expect(screen.getByRole('checkbox', { name: /gone/ })).toBeChecked()
    expect(screen.getByText('not found')).toBeInTheDocument()
    await user.click(screen.getByRole('checkbox', { name: 'web' }))
    expect(onChange).toHaveBeenCalledWith(['gone', 'web'])
  })

  it('falls back to typing when the list cannot load', async () => {
    const user = userEvent.setup()
    const onChange = vi.fn()
    renderWithQueryI18n(
      <NameChecklist
        id="apps"
        label="Apps"
        options={[]}
        value={[]}
        onChange={onChange}
        failed
      />,
    )
    await user.type(screen.getByLabelText('Apps'), 'a,b')
    expect(onChange).toHaveBeenLastCalledWith(['a', 'b'])
  })
})
