import { render, screen } from '@testing-library/react'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { describe, expect, it } from 'vitest'
import { PromoteVulnNotice } from './PromoteVulnNotice'
import environmentsEn from '../locales/en/environments.json'

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['environments'],
  defaultNS: 'environments',
  resources: { en: { environments: environmentsEn } },
  interpolation: { escapeValue: false },
})

describe('PromoteVulnNotice', () => {
  it('lists the scan counts by severity', () => {
    render(
      <I18nextProvider i18n={testI18n}>
        <PromoteVulnNotice
          vuln={{
            counts: { critical: 2, high: 1, medium: 0, low: 4, unknown: 0 },
            fixable: 2,
            threshold: 'high',
            blocked: true,
          }}
        />
      </I18nextProvider>,
    )
    expect(
      screen.getByText('Latest scan: 2 critical, 1 high, 0 medium, 4 low.'),
    ).toBeInTheDocument()
  })

  it('adds the hold sentence when the gate held the promote', () => {
    render(
      <I18nextProvider i18n={testI18n}>
        <PromoteVulnNotice
          vuln={{
            counts: { critical: 1, high: 0, medium: 0, low: 0, unknown: 0 },
            fixable: 0,
            threshold: 'critical',
            blocked: false,
            held: true,
          }}
        />
      </I18nextProvider>,
    )
    expect(screen.getByText(/Held for review/)).toBeInTheDocument()
  })
})
