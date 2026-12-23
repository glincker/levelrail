import type { AnchorHTMLAttributes, ReactNode } from 'react'
import { render, screen, waitFor } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import appRowsEn from '../../locales/en/appRows.json'
import commonEn from '../../locales/en/common.json'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AppRow } from '../AppRow'
import type { AppListEntry } from '../../types/appDetail'
import { createTestQueryClient } from '@/test/testQueryClient'

vi.mock('@tanstack/react-router', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@tanstack/react-router')>()
  return {
    ...actual,
    Link: ({
      children,
      to,
      ...rest
    }: {
      children?: ReactNode
      to?: string
    } & AnchorHTMLAttributes<HTMLAnchorElement>) => (
      <a href={to} {...rest}>
        {children}
      </a>
    ),
  }
})

function makeApp(name: string, over: Partial<AppListEntry> = {}): AppListEntry {
  return {
    name,
    image: 'nginx:1.27',
    port: 80,
    domains: ['web.example.com'],
    environment_name: 'production',
    status: { label: 'Healthy', variant: 'success' },
    ...over,
  } as AppListEntry
}

function batch(names: string[], hasTraffic: boolean, p95: number, err: number) {
  return names.map((name) => ({
    name,
    has_traffic: hasTraffic,
    p95_ms: p95,
    error_rate_5xx: err,
    rate_per_sec: 2,
    spark: [0, 1, 2, 3, 4, 5],
    last_deploy_at: new Date().toISOString(),
  }))
}

const urls: string[] = []

function stubFetch(rows: ReturnType<typeof batch>) {
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string) => {
      urls.push(String(url))
      return Promise.resolve({
        ok: true,
        status: 200,
        json: () => Promise.resolve(rows),
      } as unknown as Response)
    }),
  )
}

// The metric cells read the common namespace, so load it like the app does.
function renderRows(apps: AppListEntry[]) {
  const qc = createTestQueryClient()
  const i18n = i18next.createInstance()
  void i18n.use(initReactI18next).init({
    lng: 'en',
    ns: ['common', 'appRows'],
    defaultNS: 'appRows',
    resources: { en: { common: commonEn, appRows: appRowsEn } },
  })
  return render(
    <I18nextProvider i18n={i18n}>
      <QueryClientProvider client={qc}>
        {apps.map((a) => (
          <AppRow key={a.name} app={a} />
        ))}
      </QueryClientProvider>
    </I18nextProvider>,
  )
}

afterEach(() => {
  vi.unstubAllGlobals()
  urls.length = 0
})

describe('AppRow', () => {
  it('renders meta chips and traffic numerals, warning tone over the p95 threshold', async () => {
    stubFetch(batch(['web'], true, 800, 0.002))
    renderRows([makeApp('web')])
    expect(screen.getByText('production')).toBeInTheDocument()
    expect(screen.getByText('web.example.com')).toBeInTheDocument()
    expect(screen.getByText('Healthy').className).toContain('text-tone-success')
    expect(screen.getByText('nginx:1.27')).toBeInTheDocument()
    const p95 = await screen.findByText('800 ms')
    expect(p95.className).toContain('tone-warning')
    expect(screen.getByText('0.2%').className).toContain('muted')
    expect(
      screen.getByRole('img', { name: /Request rate for web/ }),
    ).toBeInTheDocument()
  })

  it('turns errors red past the critical threshold', async () => {
    stubFetch(batch(['web'], true, 100, 0.09))
    renderRows([makeApp('web')])
    expect((await screen.findByText('9.0%')).className).toContain('tone-danger')
  })

  it('shows placeholders without traffic', async () => {
    stubFetch(batch(['web'], false, 0, 0))
    renderRows([makeApp('web')])
    expect(await screen.findByText('No traffic')).toBeInTheDocument()
    expect(screen.queryByText(/ ms$/)).not.toBeInTheDocument()
  })

  it('issues one batched metrics request for many rows', async () => {
    const apps = Array.from({ length: 10 }, (_, i) => makeApp(`app-${i}`))
    stubFetch(
      batch(
        apps.map((a) => a.name),
        true,
        100,
        0,
      ),
    )
    renderRows(apps)
    await waitFor(() => {
      expect(screen.getAllByText('100 ms')).toHaveLength(10)
    })
    // Ingress settings carry the link port; React Query shares one read across rows.
    expect([...urls].sort()).toEqual([
      '/api/v1/apps-metrics',
      '/api/v1/settings/ingress',
    ])
  })
})

describe('AppRow failing reason', () => {
  function renderFailing(status: AppListEntry['status']) {
    stubFetch([])
    const i18n = i18next.createInstance()
    void i18n.use(initReactI18next).init({
      lng: 'en',
      ns: ['appRows'],
      defaultNS: 'appRows',
      resources: { en: { appRows: appRowsEn } },
    })
    render(
      <I18nextProvider i18n={i18n}>
        <QueryClientProvider client={createTestQueryClient()}>
          <AppRow app={makeApp('api', { status })} />
        </QueryClientProvider>
      </I18nextProvider>,
    )
  }

  it('shows the condition message and a fix link', () => {
    renderFailing({
      label: 'Attention needed',
      variant: 'destructive',
      message: 'image pull failed',
    })
    expect(screen.getByText('image pull failed')).toBeVisible()
    expect(screen.getByRole('link', { name: /View deploys/ })).toBeVisible()
  })

  it('falls back to plain words when no reason is given', () => {
    renderFailing({ label: 'Attention needed', variant: 'destructive' })
    expect(screen.getByText(/open the app to see why/)).toBeVisible()
  })

  it('shows nothing extra for a healthy app', () => {
    renderFailing({ label: 'Healthy', variant: 'success' })
    expect(screen.queryByRole('link', { name: /View deploys/ })).toBeNull()
  })
})
