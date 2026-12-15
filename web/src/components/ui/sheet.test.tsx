import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it } from 'vitest'
import { Sheet, SheetContent, SheetTitle } from './sheet'

describe('SheetContent minimize', () => {
  it('keeps children mounted with their state while minimized and restores', async () => {
    const user = userEvent.setup()
    render(
      <Sheet open>
        <SheetContent>
          <SheetTitle>Logs</SheetTitle>
          <input aria-label="draft" />
        </SheetContent>
      </Sheet>,
    )
    const input = await screen.findByLabelText('draft')
    await user.type(input, 'keep me')
    const popup = screen.getByRole('dialog')

    await user.click(screen.getByRole('button', { name: 'sheet.minimize' }))
    expect(popup).toHaveAttribute('data-minimized')
    expect(input).toBeInTheDocument()
    expect(input).toHaveValue('keep me')

    await user.click(screen.getByRole('button', { name: 'sheet.restore' }))
    expect(popup).not.toHaveAttribute('data-minimized')
    expect(screen.getByLabelText('draft')).toHaveValue('keep me')
  })
})
