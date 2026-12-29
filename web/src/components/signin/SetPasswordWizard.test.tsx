import type { FormEvent } from 'react'
import { fireEvent, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderInRouter } from '../../test/renderInRouter'
import { SetPasswordWizard } from './SetPasswordWizard'

const state = vi.hoisted(() => ({
  passkeys: [] as { id: string }[],
  left: vi.fn(),
}))

vi.mock('../account/usePasswordForm', () => ({
  usePasswordForm: (_hasPassword: boolean, onDone: () => void) => ({
    pending: false,
    onSubmit: (e: FormEvent) => {
      e.preventDefault()
      onDone()
    },
  }),
}))
vi.mock('../account/PasswordFields', () => ({ PasswordFields: () => null }))
vi.mock('../PasskeysCard', () => ({
  PasskeysRow: ({ defaultExpanded }: { defaultExpanded?: boolean }) => (
    <div data-testid="passkeys" data-expanded={String(defaultExpanded)} />
  ),
}))
vi.mock('@/queries/auth', async (original) => ({
  ...(await original<typeof import('@/queries/auth')>()),
  goAfterLogin: state.left,
}))
vi.mock('@/queries/passkeys', async (original) => ({
  ...(await original<typeof import('@/queries/passkeys')>()),
  // A passkey cannot be added here, which must not hide the ones that exist.
  passkeyUse: () => 'unsupported',
  passkeysQueryOptions: () => ({
    queryKey: ['passkeys', 'list'],
    queryFn: () => Promise.resolve(state.passkeys),
  }),
}))
vi.mock('@/queries/twoFactor', async (original) => ({
  ...(await original<typeof import('@/queries/twoFactor')>()),
  twoFactorStatusQueryOptions: () => ({
    queryKey: ['two-factor', 'status'],
    queryFn: () => Promise.resolve({ enabled: true }),
  }),
}))

afterEach(() => {
  state.passkeys = []
  state.left.mockClear()
})

describe('SetPasswordWizard', () => {
  it('lists the passkeys that outlived the reset before leaving', async () => {
    state.passkeys = [{ id: 'pk_unknown' }]
    await renderInRouter(<SetPasswordWizard />)
    fireEvent.click(await screen.findByRole('button', { name: 'Set password' }))
    expect(
      await screen.findByRole('heading', { name: 'Check your passkeys' }),
    ).toBeVisible()
    expect(await screen.findByTestId('passkeys')).toHaveAttribute(
      'data-expanded',
      'true',
    )
    expect(state.left).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole('button', { name: 'Continue' }))
    expect(state.left).toHaveBeenCalledOnce()
  })

  it('leaves at once when there is nothing to review or add', async () => {
    await renderInRouter(<SetPasswordWizard />)
    fireEvent.click(await screen.findByRole('button', { name: 'Set password' }))
    await waitFor(() => expect(state.left).toHaveBeenCalledOnce())
    expect(screen.queryByTestId('passkeys')).toBeNull()
  })
})
