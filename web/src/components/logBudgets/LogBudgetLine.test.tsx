import { render, screen } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { LogBudgetLine } from './LogBudgetLine'
import logBudgetsEn from '../../locales/en/logBudgets.json'
import { createTestQueryClient } from '@/test/testQueryClient'

vi.mock('../../hooks/useIsRoot', () => ({ useIsRoot: () => true }))
vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: React.ReactNode }) => (
    <a href="/s">{children}</a>
  ),
}))

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['logBudgets'],
  defaultNS: 'logBudgets',
  resources: { en: { logBudgets: logBudgetsEn } },
  interpolation: { escapeValue: false },
})

afterEach(() => vi.restoreAllMocks())

function json(body: unknown) {
  return new Response(JSON.stringify(body), {
    status: 200,
    headers: { 'Content-Type': 'application/json' },
  })
}

describe('LogBudgetLine', () => {
  it('shows usage, retention and a trim action when over budget', async () => {
    vi.spyOn(globalThis, 'fetch').mockImplementation(
      (input: RequestInfo | URL) =>
        Promise.resolve(
          (typeof input === 'string'
            ? input
            : input instanceof URL
              ? input.href
              : input.url
          ).includes('settings/runtime')
            ? json({
                settings: [
                  { key: 'telemetry.logs_retention', value: '720h0m0s' },
                ],
              })
            : json({
                default_budget_bytes: 0,
                apps: [
                  {
                    app: 'web',
                    bytes: 6291456,
                    lines: 1,
                    rate_bytes_per_min: 0,
                    budget_bytes: 4194304,
                    budget_custom: true,
                    percent: 150,
                    forecast_days: null,
                    trimmed_lines: 0,
                    trimmed_bytes: 0,
                  },
                ],
              }),
        ),
    )
    render(
      <I18nextProvider i18n={testI18n}>
        <QueryClientProvider client={createTestQueryClient()}>
          <LogBudgetLine app="web" />
        </QueryClientProvider>
      </I18nextProvider>,
    )
    expect(await screen.findByText('Logs use 6.0 MiB of 4.0 MiB')).toBeTruthy()
    expect(await screen.findByText(/kept 30 days/)).toBeTruthy()
    expect(screen.getByRole('button', { name: 'Trim now' })).toBeTruthy()
  })
})
