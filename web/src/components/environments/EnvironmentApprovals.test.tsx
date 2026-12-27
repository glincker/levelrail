import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { EnvironmentApprovals } from './EnvironmentApprovals'
import commonEn from '../../locales/en/common.json'
import deploysEn from '../../locales/en/deploys.json'
import { createTestQueryClient } from '@/test/testQueryClient'

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['common', 'deploys'],
  defaultNS: 'common',
  resources: { en: { common: commonEn, deploys: deploysEn } },
  interpolation: { escapeValue: false },
})

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('EnvironmentApprovals', () => {
  it('shows the load error with a retry instead of hiding approvals', async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve({
        ok: false,
        status: 500,
        statusText: 'Server Error',
        json: () => Promise.resolve({ error: 'boom' }),
        text: () => Promise.resolve('{"error":"boom"}'),
        headers: new Headers({ 'Content-Type': 'application/json' }),
      } as unknown as Response),
    )
    vi.stubGlobal('fetch', fetchMock)
    render(
      <QueryClientProvider client={createTestQueryClient()}>
        <I18nextProvider i18n={testI18n}>
          <EnvironmentApprovals environmentId="env_1" />
        </I18nextProvider>
      </QueryClientProvider>,
    )
    const retry = await screen.findByRole('button', { name: 'Retry' })
    await userEvent.click(retry)
    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalledTimes(2)
    })
  })
})
