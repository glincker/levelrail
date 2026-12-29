import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import AccessLogSearchPanel from './AccessLogSearchPanel'
import observabilityEn from '../../locales/en/observability.json'
import trafficDetailEn from '../../locales/en/trafficDetail.json'
import { createTestQueryClient } from '@/test/testQueryClient'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: React.ReactNode }) => (
    <a href="#logs">{children}</a>
  ),
}))

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['observability', 'trafficDetail'],
  defaultNS: 'observability',
  resources: {
    en: { observability: observabilityEn, trafficDetail: trafficDetailEn },
  },
  interpolation: { escapeValue: false },
})

function page(records: unknown[]) {
  return new Response(
    JSON.stringify({
      records,
      truncated: false,
      from: '2026-11-09T10:00:00Z',
      to: '2026-11-09T11:00:00Z',
      max_rows: 200,
      max_window_seconds: 86400,
    }),
    { status: 200, headers: { 'Content-Type': 'application/json' } },
  )
}

function renderPanel(appName?: string) {
  return render(
    <QueryClientProvider client={createTestQueryClient()}>
      <I18nextProvider i18n={testI18n}>
        <AccessLogSearchPanel appName={appName} />
      </I18nextProvider>
    </QueryClientProvider>,
  )
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('AccessLogSearchPanel', () => {
  it('renders rows as plain text', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          page([
            {
              time: '2026-11-09T10:30:00Z',
              host: 'a.example.com',
              method: 'GET',
              path: '/<b>x</b>',
              status: 502,
              duration_ms: 12,
              bytes_in: 0,
              bytes_out: 0,
              request_id: 'r1',
            },
          ]),
        ),
      ),
    )
    renderPanel('web')
    expect(
      await screen.findByText('a.example.com/<b>x</b>'),
    ).toBeInTheDocument()
    expect(screen.getByText('502')).toBeInTheDocument()
    expect(
      screen.getByRole('link', { name: trafficDetailEn.upstream.logs }),
    ).toBeInTheDocument()
  })

  it('shows the empty state and sends the chosen filters', async () => {
    const fetchMock = vi.fn<(url: string) => Promise<Response>>(() =>
      Promise.resolve(page([])),
    )
    vi.stubGlobal('fetch', fetchMock)
    renderPanel('web')
    expect(
      await screen.findByText(observabilityEn.accessSearch.empty),
    ).toBeInTheDocument()
    await userEvent.selectOptions(
      screen.getByLabelText(observabilityEn.accessSearch.status),
      '5xx',
    )
    await userEvent.type(
      screen.getByLabelText(observabilityEn.accessSearch.path),
      '/api/',
    )
    await userEvent.click(
      screen.getByRole('button', { name: observabilityEn.accessSearch.search }),
    )
    await waitFor(() => {
      const url = fetchMock.mock.calls.at(-1)?.[0] ?? ''
      expect(url).toContain('/api/v1/apps/web/access/search?')
      expect(url).toContain('status=5xx')
      expect(url).toContain('path=%2Fapi%2F')
    })
  })

  it('searches every app and names the app on each row', async () => {
    const fetchMock = vi.fn<(url: string) => Promise<Response>>(() =>
      Promise.resolve(
        page([
          {
            app: 'shop',
            time: '2026-11-09T10:30:00Z',
            host: 'shop.example.com',
            method: 'GET',
            path: '/cart',
            status: 500,
            duration_ms: 12,
            bytes_in: 0,
            bytes_out: 0,
            request_id: 'r2',
          },
        ]),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    renderPanel()
    expect(
      await screen.findByRole('link', { name: 'shop' }),
    ).toBeInTheDocument()
    expect(
      screen.getByRole('columnheader', {
        name: observabilityEn.accessSearch.colApp,
      }),
    ).toBeInTheDocument()
    await userEvent.selectOptions(
      screen.getByLabelText(observabilityEn.accessSearch.status),
      '5xx',
    )
    await userEvent.click(
      screen.getByRole('button', { name: observabilityEn.accessSearch.search }),
    )
    await waitFor(() => {
      const url = fetchMock.mock.calls.at(-1)?.[0] ?? ''
      expect(url).toContain('/api/v1/logs/access?')
      expect(url).toContain('status=5xx')
    })
  })

  it('puts the applied filters in the download links', async () => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(page([])))
    renderPanel('shop')
    const user = userEvent.setup()
    await user.type(screen.getByLabelText('Path prefix'), '/api/')
    await user.click(screen.getByRole('button', { name: 'Search' }))
    const href = screen
      .getByRole('link', { name: 'Download CSV' })
      .getAttribute('href')
    expect(href).toBe(
      '/api/v1/apps/shop/access/search?path=%2Fapi%2F&since=1h&format=csv',
    )
  })
})
