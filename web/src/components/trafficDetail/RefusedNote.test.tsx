import { render, screen } from '@testing-library/react'
import i18next from 'i18next'
import { initReactI18next } from 'react-i18next'
import { describe, expect, it, vi } from 'vitest'
import trafficEn from '../../locales/en/trafficDetail.json'
import { RefusedNote } from './RefusedNote'
import { isRefused } from './refused'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ to, children }: { to: string; children: React.ReactNode }) => (
    <a href={to}>{children}</a>
  ),
}))

void i18next.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['trafficDetail'],
  defaultNS: 'trafficDetail',
  resources: { en: { trafficDetail: trafficEn } },
  interpolation: { escapeValue: false },
})

describe('RefusedNote', () => {
  it('links the firewall and the app domains', () => {
    render(<RefusedNote app="web" />)
    expect(
      screen.getByText('Open firewall').closest('a')?.getAttribute('href'),
    ).toBe('/firewall')
    expect(
      screen
        .getByText('Open domain protections')
        .closest('a')
        ?.getAttribute('href'),
    ).toBe('/apps/$name/domains')
  })

  it('counts only refusals', () => {
    expect([403, 429, 404, 502].filter(isRefused)).toEqual([403, 429])
  })
})
