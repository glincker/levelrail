import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { describe, expect, it, vi } from 'vitest'
import httpsEn from '../locales/en/https.json'
import { certificatesKeys } from '../queries/certificates'
import { RenewCertificateButton } from './RenewCertificateButton'

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['https'],
  defaultNS: 'https',
  resources: { en: { https: httpsEn } },
  interpolation: { escapeValue: false },
})

const add = vi.fn()
vi.mock('@/components/ui/toast', () => ({
  toast: { add: (v: unknown) => add(v) as unknown },
}))
vi.mock('../queries/domainTlsCert', () => ({
  useRenewDomainCertificate: () => ({
    isPending: false,
    mutate: (_: undefined, o: { onSuccess: (r: unknown) => void }) => {
      o.onSuccess({
        had_stored_certificate: false,
        previous_error: 'Timeout during connect (likely firewall problem)',
      })
    },
  }),
}))

function view() {
  const client = new QueryClient()
  client.setQueryData(certificatesKeys.all, [
    {
      domain: 'x.example',
      acme_failure: { error: 'no valid A records found' },
    },
  ])
  render(
    <QueryClientProvider client={client}>
      <I18nextProvider i18n={i18n}>
        <RenewCertificateButton appName="web" domain="x.example" />
      </I18nextProvider>
    </QueryClientProvider>,
  )
}

describe('RenewCertificateButton', () => {
  it('says what is removed and waits for the confirm', async () => {
    view()
    await userEvent.click(screen.getByRole('button', { name: /renew now/i }))
    expect(screen.getByText(/certificate is removed first/)).toBeInTheDocument()
    expect(screen.getByText(/Last attempt:/)).toBeInTheDocument()
    expect(add).not.toHaveBeenCalled()
  })

  it('explains the failed attempt in plain words', async () => {
    view()
    await userEvent.click(screen.getByRole('button', { name: /renew now/i }))
    await userEvent.click(
      screen.getByRole('button', { name: 'Remove and renew' }),
    )
    expect(add).toHaveBeenCalledWith(
      expect.objectContaining({
        description: expect.stringContaining('Open port 80') as unknown,
      }),
    )
  })
})
