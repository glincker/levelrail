import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import resourceAdvisor from '../../locales/en/resourceAdvisor.json'
import { AutoApplyRow } from './AutoApplyRow'
import { createTestQueryClient } from '@/test/testQueryClient'

vi.mock('../../hooks/useExperimental', () => ({
  useExperimentalFeatures: () => ['resource-advisor'],
}))

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['resourceAdvisor'],
  defaultNS: 'resourceAdvisor',
  resources: { en: { resourceAdvisor } },
  interpolation: { escapeValue: false },
})

afterEach(() => vi.unstubAllGlobals())

describe('AutoApplyRow', () => {
  it('shows the last change and opts the app out', async () => {
    const state = {
      app: 'web',
      enabled: true,
      opt_out: false,
      status: 'reverted',
      dimension: 'memory',
      applied_at: '2026-01-02T03:04:05Z',
    }
    const fetchFn = vi.fn((_url: string, init?: RequestInit) =>
      Promise.resolve({
        ok: true,
        json: () =>
          Promise.resolve({ ...state, opt_out: init?.method === 'PUT' }),
      }),
    )
    vi.stubGlobal('fetch', fetchFn)
    render(
      <QueryClientProvider client={createTestQueryClient()}>
        <I18nextProvider i18n={i18n}>
          <AutoApplyRow name="web" />
        </I18nextProvider>
      </QueryClientProvider>,
    )
    expect(await screen.findByText(/Reverted a memory change/)).toBeTruthy()
    await userEvent.click(screen.getByRole('switch'))
    await waitFor(() =>
      expect(screen.getByRole('switch').getAttribute('aria-checked')).toBe(
        'false',
      ),
    )
  })
})
