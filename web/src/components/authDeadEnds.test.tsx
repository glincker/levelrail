import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { DeadResetLink, ResetPasswordForm } from './ResetPasswordForm'
import { TwoFactorVerifyForm } from './TwoFactorVerifyForm'
import { renderInRouter } from '@/test/renderInRouter'
import '@/test/allI18n'

vi.mock('@/hooks/useBrand', () => ({
  useBrand: () => ({ Name: 'Test Brand', BinaryName: 'testbrand' }),
}))

function stubFetch(path: string, res: () => Response) {
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string) =>
      Promise.resolve(
        url.includes(path) ? res() : Response.json({}, { status: 404 }),
      ),
    ),
  )
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('reset password dead links', () => {
  it('offers a new link when the token is missing', async () => {
    await renderInRouter(<DeadResetLink reason="missing" />)
    expect(
      screen.getByRole('link', { name: 'Request a new link' }),
    ).toHaveAttribute('href', '/forgot-password')
  })

  it('offers a new link when the server rejects the token', async () => {
    stubFetch('reset-password', () =>
      Response.json(
        { error: 'invalid or expired reset token' },
        { status: 400 },
      ),
    )
    await renderInRouter(<ResetPasswordForm token="t" />)
    await userEvent.type(screen.getByLabelText('New password'), 'longenough1')
    await userEvent.type(
      screen.getByLabelText('Confirm new password'),
      'longenough1',
    )
    await userEvent.click(
      screen.getByRole('button', { name: 'Reset password' }),
    )
    expect(
      await screen.findByRole('link', { name: 'Request a new link' }),
    ).toBeInTheDocument()
  })
})

describe('two factor lockout', () => {
  it('keeps the ticking countdown out of the announced text', async () => {
    stubFetch(
      '2fa/verify',
      () =>
        new Response('{}', { status: 429, headers: { 'Retry-After': '30' } }),
    )
    await renderInRouter(<TwoFactorVerifyForm mfaToken="m" onBack={() => {}} />)
    await userEvent.type(screen.getByLabelText('Authenticator code'), '123456')
    await userEvent.click(screen.getByRole('button', { name: 'Verify' }))
    const [ticking, announced] = await screen.findAllByText(/Too many attempts/)
    expect(ticking).toHaveAttribute('aria-hidden', 'true')
    expect(announced).toHaveClass('sr-only')
  })
})
