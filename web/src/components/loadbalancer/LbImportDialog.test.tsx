import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import { LbImportDialog } from './LbImportDialog'

const pressOutside = () =>
  userEvent.click(
    document.querySelector<HTMLElement>('[data-slot="dialog-overlay"]')!,
  )

describe('LbImportDialog outside press', () => {
  it('closes while empty', async () => {
    const onOpenChange = vi.fn()
    renderWithQueryI18n(
      <LbImportDialog appName="web" open onOpenChange={onOpenChange} />,
    )
    await pressOutside()
    await waitFor(() => expect(onOpenChange).toHaveBeenCalledWith(false))
  })

  it('keeps typed text', async () => {
    const onOpenChange = vi.fn()
    renderWithQueryI18n(
      <LbImportDialog appName="web" open onOpenChange={onOpenChange} />,
    )
    await userEvent.type(screen.getAllByRole('textbox')[0]!, 'a: 1')
    await pressOutside()
    expect(onOpenChange).not.toHaveBeenCalled()
  })
})
