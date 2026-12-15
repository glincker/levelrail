import type { ReactNode } from 'react'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { describe, expect, it, vi } from 'vitest'
import { CloudflareApexActions } from './CloudflareApexActions'
import { dnsRecordsQueryOptions } from '../../queries/dns'
import accessEn from '../../locales/en/accessSetup.json'
import domainsEn from '../../locales/en/domains.json'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children?: ReactNode }) => (
    <a href="/hubs/cloudflare">{children}</a>
  ),
}))
vi.mock('../domainAttach/AttachDialog', () => ({
  AttachDialog: ({ hostname }: { hostname?: string }) => (
    <div role="dialog">attach {hostname}</div>
  ),
}))

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['accessSetup', 'domains'],
  defaultNS: 'accessSetup',
  resources: { en: { accessSetup: accessEn, domains: domainsEn } },
})

describe('Cloudflare apex row actions', () => {
  it('offers attach (prefilled) and the hub link, nothing destructive', async () => {
    render(
      <I18nextProvider i18n={i18n}>
        <CloudflareApexActions hostname="example.com" zoneId="z1" />
      </I18nextProvider>,
    )
    await userEvent.click(screen.getByRole('button'))
    expect(await screen.findByText('Open in Cloudflare hub')).toBeTruthy()
    expect(screen.queryByText(/delete|remove/i)).toBeNull()
    await userEvent.click(screen.getByText('Attach to app'))
    expect(await screen.findByText('attach example.com')).toBeTruthy()
  })
})

describe('dns records query keys', () => {
  it('keeps the default key and adds source only when filtered', () => {
    const all = dnsRecordsQueryOptions('z')
    const cf = dnsRecordsQueryOptions('z', 'cloudflare')
    expect(all.queryKey).not.toContain('source')
    expect(cf.queryKey).toEqual([...all.queryKey, 'source', 'cloudflare'])
  })
})
