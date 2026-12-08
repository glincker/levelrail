import { QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { CommonI18n } from '../test/commonI18n'
import { createTestQueryClient } from '@/test/testQueryClient'

vi.mock('@tanstack/react-router', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@tanstack/react-router')>()),
  useNavigate: () => vi.fn(),
}))

import { AcceptInviteForm } from './AcceptInviteForm'

function renderForm(status: number, body: object) {
  const fetchMock = vi.fn(() =>
    Promise.resolve(new Response(JSON.stringify(body), { status })),
  )
  vi.stubGlobal('fetch', fetchMock)
  render(
    <QueryClientProvider client={createTestQueryClient()}>
      <CommonI18n>
        <AcceptInviteForm token="tok" />
      </CommonI18n>
    </QueryClientProvider>,
  )
  return fetchMock
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('AcceptInviteForm preview', () => {
  it('shows who the invite is for, sending the token in the body', async () => {
    const fetchMock = renderForm(200, {
      email: 'new@example.com',
      role: 'viewer',
      expires_at: '2030-01-01T00:00:00Z',
    })
    expect(await screen.findByText('new@example.com')).toBeInTheDocument()
    expect(fetchMock).toHaveBeenCalledWith(
      '/api/v1/invites/preview',
      expect.objectContaining({ body: '{"token":"tok"}' }),
    )
  })

  it('says a dead invite is invalid before any password is typed', async () => {
    renderForm(404, { error: 'invalid or expired invite' })
    expect(await screen.findByText(/no longer valid/)).toBeInTheDocument()
    expect(screen.queryByLabelText('Password')).not.toBeInTheDocument()
  })
})
