import type { ReactNode } from 'react'
import { render, screen } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { DomainNameCell } from './DomainRow'
import httpsEn from '../locales/en/https.json'
import type { Domain } from '../queries/domains'
import { AllI18n } from '@/test/allI18n'
import { createTestQueryClient } from '@/test/testQueryClient'

vi.mock('@tanstack/react-router', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@tanstack/react-router')>()),
  Link: ({ children }: { children?: ReactNode }) => <a href="/">{children}</a>,
}))

const domain: Domain = {
  domain: 'app.example.com',
  service_name: 'web',
  waf_enabled: false,
  has_redirect: false,
  maintenance_enabled: false,
  has_basic_auth: false,
  acme_failure: {
    error: 'dns-01: 403 forbidden creating the _acme-challenge TXT record',
    renewal: false,
    at: '2026-01-01T00:00:00Z',
    reason: 'x',
    action: 'check_logs',
  },
}

describe('DomainNameCell DNS token refusal', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('names the refused token in the row and its tooltip', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => new Promise<Response>(() => undefined)),
    )
    render(
      <AllI18n>
        <QueryClientProvider client={createTestQueryClient()}>
          <DomainNameCell domain={domain} />
        </QueryClientProvider>
      </AllI18n>,
    )
    const next = httpsEn.certHub.acmeFail.dns_permission
    const text = await screen.findByText(next)
    expect(text.closest('p')?.getAttribute('title')).toContain(next)
  })
})
