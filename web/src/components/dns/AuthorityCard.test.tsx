// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest'
import { cleanup, render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { I18nextProvider } from 'react-i18next'
import i18n from '../../i18n'
import { AuthorityCard } from './AuthorityCard'

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

describe('AuthorityCard', () => {
  it('lists risks as sent', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValue(
        new Response(
          JSON.stringify({
            name_servers: [{ name: 'ns1.example.com', provider: 'other' }],
            risks: ['no NS records found'],
          }),
        ),
      ),
    )
    render(
      <I18nextProvider i18n={i18n}>
        <QueryClientProvider client={new QueryClient()}>
          <AuthorityCard domain="a.example.com" />
        </QueryClientProvider>
      </I18nextProvider>,
    )
    expect(await screen.findByText('no NS records found')).toBeTruthy()
    expect(screen.getByText('ns1.example.com')).toBeTruthy()
  })
})
