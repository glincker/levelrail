import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import type { ReactNode } from 'react'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { ApiError } from '../lib/apiError'
import httpsEn from '../locales/en/https.json'
import type { CertificateCenterRow } from '../lib/certificateCenter'
import { CertificateCenterTable } from './CertificateCenterTable'

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['https'],
  defaultNS: 'https',
  resources: { en: { https: httpsEn } },
  interpolation: { escapeValue: false },
})

const renew = vi.hoisted(() => vi.fn())
vi.mock('../queries/domainTlsCert', () => ({ renewDomainCertificate: renew }))
vi.mock('./RenewCertificateButton', () => ({
  RenewCertificateButton: () => null,
}))
vi.mock('./DomainTLSCertControl', () => ({ DomainTLSCertControl: () => null }))
vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: ReactNode }) => <a>{children}</a>,
}))

function row(
  domain: string,
  renewal: 'ok' | 'stalled' = 'stalled',
): CertificateCenterRow {
  return {
    domain,
    appName: 'web',
    cert: {
      domain,
      issuer: 'R11',
      not_before: '2026-01-01T00:00:00Z',
      not_after: '2026-02-01T00:00:00Z',
      status: 'expired',
      renewal,
      source: 'acme',
    },
  }
}

function renderTable(rows: CertificateCenterRow[]) {
  render(
    <QueryClientProvider client={new QueryClient()}>
      <I18nextProvider i18n={i18n}>
        <CertificateCenterTable rows={rows} />
      </I18nextProvider>
    </QueryClientProvider>,
  )
}

describe('CertificateCenterTable', () => {
  afterEach(() => {
    renew.mockReset()
  })

  it('retries only stalled domains', async () => {
    renew.mockResolvedValue({})
    renderTable([row('a.test'), row('b.test', 'ok'), row('c.test')])
    await userEvent.click(
      screen.getByRole('button', { name: /retry all stalled/i }),
    )
    await waitFor(() => {
      expect(renew).toHaveBeenCalledTimes(2)
    })
    expect(renew).not.toHaveBeenCalledWith('web', 'b.test')
  })

  it('stops on a rate limit', async () => {
    renew.mockRejectedValue(new ApiError(429, 'slow down'))
    renderTable([row('a.test'), row('c.test')])
    await userEvent.click(
      screen.getByRole('button', { name: /retry all stalled/i }),
    )
    await waitFor(() => {
      expect(
        screen.getByRole('button', { name: /retry all stalled/i }),
      ).toBeEnabled()
    })
    expect(renew).toHaveBeenCalledTimes(1)
  })
})
