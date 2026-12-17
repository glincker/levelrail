import type { AnchorHTMLAttributes, ReactNode } from 'react'
import { render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import commonEn from '../../locales/en/common.json'
import { VersionFooterView } from './VersionFooter'

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['common'],
  defaultNS: 'common',
  resources: { en: { common: commonEn } },
  interpolation: { escapeValue: false },
})

vi.mock('@tanstack/react-router', () => ({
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
}))

function show(props: Parameters<typeof VersionFooterView>[0]) {
  return render(
    <I18nextProvider i18n={i18n}>
      <VersionFooterView {...props} />
    </I18nextProvider>,
  )
}

describe('VersionFooterView', () => {
  it('shows version, links to updates and reflects degraded health', () => {
    show({
      current: '0.9.1',
      latest: '0.9.1',
      updateAvailable: false,
      status: 'degraded',
    })
    expect(screen.getByText('v0.9.1')).toBeTruthy()
    expect(screen.getByRole('link').getAttribute('href')).toBe(
      '/settings/updates',
    )
    expect(screen.getByTestId('health-dot').getAttribute('data-status')).toBe(
      'degraded',
    )
    expect(screen.getByTestId('version-status').textContent).toBe('Degraded')
  })

  it('labels a pending update and keeps the version in the title', () => {
    show({
      current: '0.9.0',
      latest: '0.9.1',
      updateAvailable: true,
      status: 'update',
    })
    expect(screen.getByTestId('version-status').textContent).toBe(
      'Update available',
    )
    expect(screen.getByRole('link').getAttribute('title')).toContain('v0.9.1')
    expect(screen.getByTestId('health-dot').getAttribute('data-status')).toBe(
      'update',
    )
  })

  it('labels a healthy current version as up to date', () => {
    show({
      current: '0.9.1',
      latest: '0.9.1',
      updateAvailable: false,
      status: 'healthy',
    })
    expect(screen.getByTestId('version-status').textContent).toBe('Up to date')
  })

  it('still says an update is available when the latest version is unknown', () => {
    show({
      current: '0.8.0',
      latest: null,
      updateAvailable: true,
      status: 'healthy',
    })
    expect(screen.getByTestId('version-status').textContent).toBe(
      'Update available',
    )
  })
})
