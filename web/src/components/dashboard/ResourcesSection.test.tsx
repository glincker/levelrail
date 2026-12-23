import type { AnchorHTMLAttributes, ReactNode } from 'react'
import { render, screen } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { describe, expect, it, vi } from 'vitest'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { HostCard, ResourcesView } from './ResourcesSection'
import type { HostGauge } from '../../lib/fleetResources'
import type { DashboardResources } from '../../queries/dashboardResources'
import commonEn from '../../locales/en/common.json'
import dashboardEn from '../../locales/en/dashboard.json'
import { createTestQueryClient } from '@/test/testQueryClient'

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['dashboard', 'common'],
  defaultNS: 'dashboard',
  fallbackNS: 'common',
  resources: { en: { dashboard: dashboardEn, common: commonEn } },
  interpolation: { escapeValue: false },
})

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

const GIB = 1024 ** 3

function renderUi(ui: ReactNode) {
  return render(
    <QueryClientProvider client={createTestQueryClient()}>
      <I18nextProvider i18n={i18n}>{ui}</I18nextProvider>
    </QueryClientProvider>,
  )
}

const full: HostGauge = {
  id: 'n1',
  name: 'edge-fra-1',
  isLocal: false,
  cpu: { percent: 22, cores: 2 },
  memory: { usedBytes: 8 * GIB, totalBytes: 16 * GIB },
  disk: { usedBytes: 20 * GIB, totalBytes: 80 * GIB },
}

describe('HostCard', () => {
  it('keeps values on one line inside the shared label grid', () => {
    renderUi(<HostCard host={full} />)
    const mem = screen.getByText(/^8(\.0)? GiB \/ 16(\.0)? GiB$/)
    expect(mem.className).toContain('whitespace-nowrap')
    expect(mem.className).toContain('tabular-nums')
    expect(mem.parentElement?.className).toContain('grid-cols-[4.5rem_')
    expect(screen.getByText('22.0% of 2 cores').className).toContain(
      'whitespace-nowrap',
    )
  })

  it('shows the control plane card in the same row format', () => {
    renderUi(
      <HostCard host={{ ...full, name: 'this-server', isLocal: true }} />,
    )
    expect(screen.getByText('Control plane')).toBeTruthy()
    const row = screen.getByText('22.0% of 2 cores').parentElement
    expect(row?.className).toBe(
      screen.getByText('Memory').parentElement?.className,
    )
  })

  it('shows only the percent when cores are unknown, with the scope in a tooltip', () => {
    renderUi(<HostCard host={{ ...full, cpu: { percent: 22 } }} />)
    const v = screen.getByText('22.0%')
    expect(v.getAttribute('title')).toBe('22.0% across containers')
    expect(screen.queryByText(/across containers$/)).toBeNull()
  })

  it('truncates a long name and exposes it as a title', () => {
    renderUi(
      <HostCard host={{ ...full, name: 'a-very-long-server-name-01' }} />,
    )
    const h = screen.getByRole('heading', {
      name: 'a-very-long-server-name-01',
    })
    expect(h.getAttribute('tabindex')).toBeNull()
    expect(h.className).toContain('truncate')
  })
})

describe('ResourcesView count', () => {
  it('labels the count as servers', () => {
    const data: DashboardResources = {
      isPending: false,
      gauges: [full, { ...full, id: 'n2' }],
      consumers: [],
      breakdown: undefined,
      databaseCount: 0,
    }
    renderUi(<ResourcesView data={data} />)
    expect(screen.getByText('2 servers')).toBeTruthy()
  })
})
