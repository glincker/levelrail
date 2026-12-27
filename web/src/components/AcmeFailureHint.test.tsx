import { render, screen } from '@testing-library/react'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { describe, expect, it } from 'vitest'
import domainsEn from '../locales/en/domains.json'
import httpsEn from '../locales/en/https.json'
import type { AcmeAction } from '../queries/domainCheck'
import { AcmeFailureHint } from './AcmeFailureHint'

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['domains', 'https'],
  defaultNS: 'domains',
  resources: { en: { domains: domainsEn, https: httpsEn } },
  interpolation: { escapeValue: false },
})

function view(error: string, action: AcmeAction) {
  render(
    <I18nextProvider i18n={i18n}>
      <AcmeFailureHint
        failure={{ error, action, reason: '', renewal: false, at: '' }}
      />
    </I18nextProvider>,
  )
}

describe('AcmeFailureHint', () => {
  it('says when a rate limit lifts', () => {
    view(
      'too many certificates: retry after 2026-12-21 10:00:00 UTC',
      'wait_rate_limit',
    )
    expect(
      screen.getByText(/Try again after 2026-12-21 10:00:00 UTC/),
    ).toBeTruthy()
  })

  it('names the DNS token when the provider refused the record', () => {
    view('dns-01: _acme-challenge: 403 forbidden', 'check_logs')
    expect(screen.getByText(/DNS provider refused/)).toBeTruthy()
  })

  it('shows the CA error without opening anything', () => {
    view('dns-01: _acme-challenge: 403 forbidden', 'check_logs')
    expect(screen.getByText(domainsEn.acme.caError)).toBeTruthy()
    expect(
      screen.getByText('dns-01: _acme-challenge: 403 forbidden'),
    ).toBeVisible()
  })
})
