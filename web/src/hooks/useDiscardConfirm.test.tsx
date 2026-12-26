import { describe, expect, it, vi } from 'vitest'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useDiscardConfirm } from './useUnsavedGuard'

function Harness({
  dirty,
  onClose,
}: Readonly<{ dirty: boolean; onClose: () => void }>) {
  const { requestClose, node } = useDiscardConfirm(dirty, onClose)
  return (
    <>
      <button type="button" onClick={requestClose}>
        close editor
      </button>
      {node}
    </>
  )
}

describe('useDiscardConfirm', () => {
  it('closes a clean editor at once', async () => {
    const onClose = vi.fn()
    render(<Harness dirty={false} onClose={onClose} />)
    await userEvent.click(screen.getByText('close editor'))
    expect(onClose).toHaveBeenCalledTimes(1)
    expect(screen.queryByRole('dialog')).toBeNull()
  })

  it('asks before closing a dirty editor', async () => {
    const onClose = vi.fn()
    render(<Harness dirty onClose={onClose} />)
    await userEvent.click(screen.getByText('close editor'))
    expect(onClose).not.toHaveBeenCalled()
    expect(await screen.findByRole('dialog')).toBeInTheDocument()
  })
})
