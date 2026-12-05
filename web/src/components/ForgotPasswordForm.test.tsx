import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { ForgotPasswordForm } from './ForgotPasswordForm'
import { renderInRouter } from '@/test/renderInRouter'

function stubServer(emailConfigured: boolean) {
  const fetchMock = vi.fn((url: string) =>
    Promise.resolve(
      url.includes('login-options')
        ? Response.json({
            code_login: false,
            trusted_device_days: 0,
            email_configured: emailConfigured,
          })
        : url.includes('forgot-password')
          ? new Response(null, { status: 204 })
          : Response.json({}, { status: 404 }),
    ),
  )
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('ForgotPasswordForm', () => {
  it('shows the other ways back in, and promises no email, without SMTP', async () => {
    stubServer(false)
    await renderInRouter(<ForgotPasswordForm />)
    expect(await screen.findByText(/recover-admin/)).toBeInTheDocument()
    expect(screen.getByText(/ask an administrator/i)).toBeInTheDocument()
    expect(
      screen.queryByRole('button', { name: /send reset link/i }),
    ).toBeNull()
  })

  it('accepts a plain username when email is configured', async () => {
    const fetchMock = stubServer(true)
    await renderInRouter(<ForgotPasswordForm />)
    const field = await screen.findByLabelText('Email or username')
    expect(field).toHaveAttribute('type', 'text')
    await userEvent.type(field, 'admin')
    await userEvent.click(
      screen.getByRole('button', { name: /send reset link/i }),
    )
    await waitFor(() =>
      expect(fetchMock).toHaveBeenCalledWith(
        '/api/v1/auth/forgot-password',
        expect.objectContaining({ body: JSON.stringify({ email: 'admin' }) }),
      ),
    )
    expect(
      await screen.findByText(/reset link is on its way/i),
    ).toBeInTheDocument()
  })
})
