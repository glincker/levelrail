// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest'
import { cleanup, render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { I18nextProvider } from 'react-i18next'
import i18n from '../../i18n'
import { MailDnsPanel } from './MailDnsPanel'

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

describe('MailDnsPanel applied records', () => {
  it('says when none were added', async () => {
    vi.stubGlobal(
      'fetch',
      vi
        .fn()
        .mockImplementation(() =>
          Promise.resolve(
            new Response(
              JSON.stringify({ domain: 'example.com', entries: [] }),
            ),
          ),
        ),
    )
    render(
      <I18nextProvider i18n={i18n}>
        <QueryClientProvider client={new QueryClient()}>
          <MailDnsPanel
            onReport={() => undefined}
            defaults={{ domain: 'example.com', hostname: '' }}
          />
        </QueryClientProvider>
      </I18nextProvider>,
    )
    expect(
      await screen.findByText(
        'No records were added by Levelrail for this domain.',
      ),
    ).toBeTruthy()
  })
})
