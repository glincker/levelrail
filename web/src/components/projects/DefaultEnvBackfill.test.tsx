// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest'
import { cleanup, render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { I18nextProvider } from 'react-i18next'
import i18n from '../../i18n'
import { DefaultEnvBackfill } from './DefaultEnvBackfill'
vi.mock('../../hooks/useAbilities', () => ({
  useAbilities: () => ({ role: 'admin', can: () => true }),
}))

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

describe('DefaultEnvBackfill', () => {
  it('offers the action when a project has none', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn().mockImplementation(() =>
        Promise.resolve(
          new Response(
            JSON.stringify({
              environment_name: 'production',
              projects: [{ project_id: 'p1', name: 'shop', action: 'create' }],
              applied: 0,
            }),
          ),
        ),
      ),
    )
    render(
      <I18nextProvider i18n={i18n}>
        <QueryClientProvider client={new QueryClient()}>
          <DefaultEnvBackfill />
        </QueryClientProvider>
      </I18nextProvider>,
    )
    expect(
      await screen.findByRole('button', { name: 'Add it to all' }),
    ).toBeTruthy()
  })
})
