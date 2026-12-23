import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { ModalShell } from '@/components/ui/modal-shell'
import { Wrap } from './onboardingTestKit'

vi.mock('../../queries/emailSettings', () => ({
  useEmailSettings: () => ({ data: {} }),
}))
vi.mock('../email/EmailProvidersCard', () => ({
  EmailProvidersCard: () => <input aria-label="host" />,
}))
vi.mock('../email/EmailSenderCard', () => ({ EmailSenderCard: () => null }))

import EmailStep from './EmailStep'

describe('EmailStep', () => {
  it('keeps the flow open when Escape is pressed in the form', () => {
    const onOpenChange = vi.fn()
    render(
      <ModalShell open onOpenChange={onOpenChange} title="Setup">
        <EmailStep />
      </ModalShell>,
      { wrapper: Wrap },
    )
    const field = screen.getByLabelText('host')
    fireEvent.change(field, { target: { value: 'smtp.example.com' } })
    fireEvent.keyDown(field, { key: 'Escape' })
    expect(onOpenChange).not.toHaveBeenCalled()
    expect(field).toHaveValue('smtp.example.com')
  })
})
