import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { StatusPasswordForm } from './StatusPasswordForm'
import '@/test/allI18n'

vi.mock('../../hooks/useAbilities', () => ({
  useAbilities: () => ({ can: () => true }),
}))

const saved = {
  enabled: true,
  title: 'Acme',
  description: '',
  custom_domain: '',
}

describe('StatusPasswordForm', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('counts bytes and warns on a page without TLS', async () => {
    render(
      <QueryClientProvider client={new QueryClient()}>
        <StatusPasswordForm saved={saved} />
      </QueryClientProvider>,
    )
    expect(screen.getByText(/plain HTTP/)).toBeInTheDocument()
    await userEvent.type(
      screen.getByLabelText('Page password'),
      '\u00e9'.repeat(37),
    )
    expect(screen.getByRole('button', { name: 'Set password' })).toBeDisabled()
    expect(screen.getByText(/longer than 72 bytes/)).toBeInTheDocument()
  })

  it('sends the new password with the stored settings', async () => {
    const fetchMock = vi.fn().mockResolvedValue(Response.json(saved))
    vi.stubGlobal('fetch', fetchMock)
    render(
      <QueryClientProvider client={new QueryClient()}>
        <StatusPasswordForm saved={saved} />
      </QueryClientProvider>,
    )
    const submit = screen.getByRole('button', { name: 'Set password' })
    await userEvent.type(screen.getByLabelText('Page password'), 'short')
    expect(submit).toBeDisabled()
    await userEvent.type(
      screen.getByLabelText('Page password'),
      'er-and-longer',
    )
    await userEvent.click(submit)
    const [, init] = fetchMock.mock.calls[0] as [string, RequestInit]
    expect(JSON.parse(init.body as string)).toMatchObject({
      title: 'Acme',
      password: 'shorter-and-longer',
    })
  })
})
