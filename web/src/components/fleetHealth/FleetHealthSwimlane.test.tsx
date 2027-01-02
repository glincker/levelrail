import type { ReactNode } from 'react'
import { render, screen } from '@testing-library/react'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { describe, expect, it, vi } from 'vitest'
import FleetHealthSwimlane from './FleetHealthSwimlane'
import dashboardEn from '../../locales/en/dashboard.json'

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['dashboard'],
  defaultNS: 'dashboard',
  resources: { en: { dashboard: dashboardEn } },
  interpolation: { escapeValue: false },
})

vi.mock('@tanstack/react-router', () => ({
  Link: ({
    children,
    to,
    ...rest
  }: {
    children?: ReactNode
    to: string
    'aria-label'?: string
  }) => (
    <a href={to} aria-label={rest['aria-label']}>
      {children}
    </a>
  ),
}))

vi.mock('@/queries/fleetHealth', () => ({
  useFleetHealth: () => ({
    data: {
      window: '24h',
      since: '2026-01-01T00:00:00Z',
      until: '2026-01-01T01:30:00Z',
      bucket_seconds: 1800,
      truncated: false,
      apps: [
        {
          name: 'web',
          buckets: ['up', 'up', 'down'],
          markers: [
            { at: '2026-01-01T00:10:00Z', kind: 'deploy', id: 'dep_1' },
          ],
        },
      ],
    },
  }),
}))

describe('FleetHealthSwimlane', () => {
  it('merges equal buckets and links each segment and marker', () => {
    render(
      <I18nextProvider i18n={i18n}>
        <FleetHealthSwimlane />
      </I18nextProvider>,
    )
    expect(screen.getByRole('link', { name: /^web: Up/ })).toHaveAttribute(
      'href',
      '/apps/$name/health',
    )
    expect(screen.getByRole('link', { name: /^web: Down/ })).toHaveAttribute(
      'href',
      '/apps/$name/alerts',
    )
    // Segment width follows its bucket count.
    expect(
      screen.getByRole('link', { name: /^web: Up/ }).childElementCount,
    ).toBe(2)
    expect(
      screen.getByRole('link', { name: /^web: Down/ }).childElementCount,
    ).toBe(1)
    expect(
      screen.getByRole('link', { name: /^Deploy of web/ }),
    ).toHaveAttribute('href', '/apps/$name/deploys/$deployId/logs')
  })
})
