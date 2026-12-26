import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import { DnsProviderPicker } from './DnsProviderPicker'

const state = {
  providers: [],
  default: { provider: 'custom', inherited: false },
  effective: {
    provider: 'custom',
    custom_base_domain: 'apps.example.com',
    inherited: false,
  },
}

function json(body: unknown): Response {
  return {
    ok: true,
    status: 200,
    json: () => Promise.resolve(body),
  } as unknown as Response
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('DnsProviderPicker', () => {
  it('offers the dig command behind a button that names what it opens', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((_: RequestInfo | URL, init?: RequestInit) =>
        Promise.resolve(
          json(
            init?.method === 'POST'
              ? {
                  status: 'ok',
                  provider: 'custom',
                  message: 'resolves',
                  dig_command: 'dig +short test.apps.example.com',
                }
              : state,
          ),
        ),
      ),
    )
    const user = userEvent.setup()
    renderWithQueryI18n(<DnsProviderPicker />)
    await user.click(
      await screen.findByRole('button', { name: 'Test resolution' }),
    )
    await user.click(
      await screen.findByRole('button', { name: 'Show dig command' }),
    )
    expect(
      await screen.findByRole('group', { name: 'Check by hand with dig' }),
    ).toHaveTextContent('dig +short test.apps.example.com')
  })
})
