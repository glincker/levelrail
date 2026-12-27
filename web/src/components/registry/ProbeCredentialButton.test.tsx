import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { ProbeCredentialButton } from './ProbeCredentialButton'
import { createTestQueryClient } from '@/test/testQueryClient'
import { AllI18n } from '@/test/allI18n'

afterEach(() => {
  vi.unstubAllGlobals()
})

function view(password: string) {
  return (
    <AllI18n>
      <QueryClientProvider client={client}>
        <ProbeCredentialButton
          host="ghcr.io"
          username="bot"
          password={password}
        />
      </QueryClientProvider>
    </AllI18n>
  )
}

const client = createTestQueryClient()

describe('ProbeCredentialButton', () => {
  it('shows the registry answer and drops it once the password changes', async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve(
        new Response(
          JSON.stringify({
            ok: false,
            message: 'The registry refused the login.',
            tested_at: '2026-01-01T00:00:00Z',
          }),
          { status: 200, headers: { 'Content-Type': 'application/json' } },
        ),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    const user = userEvent.setup()
    const { rerender } = render(view('bad'))

    await user.click(screen.getByRole('button', { name: 'Test connection' }))
    expect(
      await screen.findByText('The registry refused the login.'),
    ).toBeInTheDocument()
    expect(fetchMock).toHaveBeenCalledWith(
      '/api/v1/registry-credentials/test',
      expect.objectContaining({ method: 'POST' }),
    )

    rerender(view('better'))
    expect(
      screen.queryByText('The registry refused the login.'),
    ).not.toBeInTheDocument()
  })

  it('is disabled until a password is typed', () => {
    render(view(''))
    expect(
      screen.getByRole('button', { name: 'Test connection' }),
    ).toBeDisabled()
  })
})
