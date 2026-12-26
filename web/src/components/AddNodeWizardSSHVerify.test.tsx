import { fireEvent, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import { SSHFailureNotice } from './AddNodeWizardSSHVerify'

describe('SSHFailureNotice', () => {
  it('gives one fix line and a way to try again', async () => {
    const onRetry = vi.fn()
    renderWithQueryI18n(
      <SSHFailureNotice
        message="user is not root and has no passwordless sudo"
        onRetry={onRetry}
      />,
    )
    expect(await screen.findByText(/Connect as root/)).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: 'Try again' }))
    expect(onRetry).toHaveBeenCalledOnce()
  })
})
