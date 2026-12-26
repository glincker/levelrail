// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest'
import { cleanup, render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { I18nextProvider } from 'react-i18next'
import i18n from '../../i18n'
import { InstallJobProgress } from './InstallJobProgress'
vi.mock('../../hooks/useAbilities', () => ({
  useAbilities: () => ({ role: 'admin', can: () => true }),
}))

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

describe('InstallJobProgress leftovers', () => {
  it('offers removal for a failed first install', async () => {
    vi.stubGlobal(
      'fetch',
      vi
        .fn()
        .mockImplementation(() =>
          Promise.resolve(new Response(JSON.stringify([]))),
        ),
    )
    render(
      <I18nextProvider i18n={i18n}>
        <QueryClientProvider client={new QueryClient()}>
          <InstallJobProgress
            job={{
              id: 'j1',
              plugin_id: 'example-notify',
              version: '1.0.0',
              state: 'failed',
              steps: [],
            }}
            readError=""
            fromVersion=""
          />
        </QueryClientProvider>
      </I18nextProvider>,
    )
    expect(
      await screen.findByRole('button', { name: 'Remove leftovers' }),
    ).toBeTruthy()
  })
})
