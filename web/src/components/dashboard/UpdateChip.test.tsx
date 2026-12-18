import type { AnchorHTMLAttributes, ReactNode } from 'react'
import { render, screen } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import dashboardEn from '../../locales/en/dashboard.json'
import { resetDismissedForTests } from '../../lib/updateDismiss'
import { UpdateChipView } from './UpdateChip'

const root = vi.hoisted(() => ({ value: true }))
vi.mock('../../hooks/useIsRoot', () => ({ useIsRoot: () => root.value }))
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

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['dashboard'],
  defaultNS: 'dashboard',
  resources: { en: { dashboard: dashboardEn } },
  interpolation: { escapeValue: false },
})

const info = {
  current_version: '0.8.3',
  latest_version: '0.8.6',
  update_available: true,
  release_url: 'https://example.test/notes',
  published_at: null,
}

function show() {
  render(
    <I18nextProvider i18n={i18n}>
      <UpdateChipView info={info} />
    </I18nextProvider>,
  )
}

describe('UpdateChipView', () => {
  beforeEach(() => {
    resetDismissedForTests()
    root.value = true
  })

  it('links to the release notes and, for root, the update page', () => {
    show()
    expect(
      screen.getByRole('link', { name: "What's new" }).getAttribute('href'),
    ).toBe('https://example.test/notes')
    expect(
      screen.getByRole('link', { name: 'Update' }).getAttribute('href'),
    ).toBe('/settings/updates')
  })

  it('hides the update action for non-root users', () => {
    root.value = false
    show()
    expect(screen.queryByRole('link', { name: 'Update' })).toBeNull()
    expect(screen.getByRole('link', { name: "What's new" })).toBeTruthy()
  })
})
