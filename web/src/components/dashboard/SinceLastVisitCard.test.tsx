import type { ReactNode } from 'react'
import { render, screen } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { SinceLastVisitCard } from './SinceLastVisitCard'
import dashboardEn from '../../locales/en/dashboard.json'
import { createTestQueryClient } from '@/test/testQueryClient'

vi.mock('@tanstack/react-router', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@tanstack/react-router')>()
  return {
    ...actual,
    Link: ({ children, to }: { children?: ReactNode; to?: string }) => (
      <a href={to}>{children}</a>
    ),
  }
})

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['dashboard'],
  defaultNS: 'dashboard',
  resources: { en: { dashboard: dashboardEn } },
  interpolation: { escapeValue: false },
})

const deploy = (app: string, status: string, at: string) => ({
  id: app,
  app,
  status,
  trigger: 'manual',
  started_at: at,
  finished_at: at,
})

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('SinceLastVisitCard', () => {
  it('shows only newer events and links a failure to its log', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) =>
        Promise.resolve({
          ok: true,
          status: 200,
          headers: new Headers(),
          json: () =>
            Promise.resolve(
              String(url).includes('/api/v1/deployments')
                ? {
                    items: [
                      deploy('shop', 'failed', '2026-05-02T00:00:00Z'),
                      deploy('old', 'ready', '2026-04-01T00:00:00Z'),
                    ],
                  }
                : [],
            ),
        }),
      ),
    )
    render(
      <I18nextProvider i18n={i18n}>
        <QueryClientProvider client={createTestQueryClient()}>
          <SinceLastVisitCard since={Date.parse('2026-05-01T00:00:00Z')} />
        </QueryClientProvider>
      </I18nextProvider>,
    )
    expect(await screen.findByText('Deploy of shop failed')).toBeTruthy()
    expect(screen.getByRole('link').getAttribute('href')).toBe(
      '/apps/$name/deploys/$deployId/logs',
    )
    expect(screen.queryByText(/old/)).toBeNull()
  })
})
