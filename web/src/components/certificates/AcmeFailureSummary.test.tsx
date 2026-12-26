import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import commonEn from '../../locales/en/common.json'
import httpsEn from '../../locales/en/https.json'
import type { AcmeFailure } from '../../queries/domainCheck'
import { AcmeFailureSummary } from './AcmeFailureSummary'

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['https'],
  defaultNS: 'https',
  resources: { en: { https: httpsEn, common: commonEn } },
  interpolation: { escapeValue: false },
})

const can = vi.fn<(a: string) => boolean>(() => true)
vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({ role: 'admin', can }),
}))
const mutate = vi.fn()
vi.mock('../../queries/domainTlsCert', () => ({
  useRenewDomainCertificate: () => ({ mutate, isPending: false }),
}))

const failure = (error: string): AcmeFailure => ({
  error,
  renewal: false,
  at: '2026-12-20T00:00:00Z',
  reason: '',
  action: 'check_logs',
})

function view(error: string, canRetry = true) {
  return render(
    <QueryClientProvider client={new QueryClient()}>
      <I18nextProvider i18n={i18n}>
        <AcmeFailureSummary
          failure={failure(error)}
          appName="web"
          domain="x.example"
          canRetry={canRetry}
        />
      </I18nextProvider>
    </QueryClientProvider>,
  )
}

describe('AcmeFailureSummary', () => {
  beforeEach(() => {
    mutate.mockClear()
    can.mockImplementation(() => true)
  })

  it('shows the plain sentence, the raw text with copy, and retries', async () => {
    view('Timeout during connect (likely firewall problem)')
    expect(
      screen.getByText(/could not reach this server on port 80/i),
    ).toBeTruthy()
    expect(screen.getByText(/Timeout during connect/)).toBeVisible()
    expect(screen.getByRole('button', { name: 'Copy' })).toBeTruthy()
    await userEvent.click(screen.getByRole('button', { name: /renew now/i }))
    await userEvent.click(
      screen.getByRole('button', { name: 'Remove and renew' }),
    )
    expect(mutate).toHaveBeenCalledTimes(1)
  })

  it('hides retry without the ability', () => {
    can.mockImplementation(() => false)
    view('no valid A records')
    expect(screen.queryByRole('button', { name: /renew/i })).toBeNull()
  })

  it('offers no retry for a rate limit and says when to try again', () => {
    view('too many certificates: retry after 2026-12-21 10:00:00 UTC: docs')
    expect(screen.queryByRole('button', { name: /renew/i })).toBeNull()
    expect(
      screen.getByText(/Try again after 2026-12-21 10:00:00 UTC/),
    ).toBeTruthy()
  })
})
