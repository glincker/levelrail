import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import ssoEn from '../../../locales/en/sso.json'
import type { SSOSettings } from '@/queries/sso'
import { SSOEnforcementCard } from './SSOEnforcementCard'

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  resources: { en: { sso: ssoEn } },
  ns: ['sso'],
  defaultNS: 'sso',
})

const settings: SSOSettings = {
  enforce_sso: false,
  sp_certificate: '',
  base_url: 'https://dash.example.com',
  master_key_missing: false,
  scim_base_url: '',
  scim_default_role_id: '',
}

afterEach(() => vi.unstubAllGlobals())

describe('SSOEnforcementCard', () => {
  it('names the accounts that block enforcement and offers to bind each', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string, init?: RequestInit) =>
        Promise.resolve(
          init?.method === 'PUT'
            ? Response.json(
                {
                  error: 'cannot require single sign-on',
                  code: 'sso_unlinked_accounts',
                  accounts: ['dana@example.com'],
                },
                { status: 409 },
              )
            : Response.json(url.endsWith('/connections') ? [] : {}),
        ),
      ),
    )
    render(
      <QueryClientProvider client={new QueryClient()}>
        <I18nextProvider i18n={i18n}>
          <SSOEnforcementCard settings={settings} />
        </I18nextProvider>
      </QueryClientProvider>,
    )
    await userEvent.click(screen.getByRole('switch'))
    expect(await screen.findByText('dana@example.com')).toBeVisible()
    await userEvent.click(
      screen.getByRole('button', {
        name: 'Bind NameID for dana@example.com',
      }),
    )
    expect(await screen.findByLabelText('NameID')).toBeVisible()
  })

  it('offers no bind for an account that has its own sign-in', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string, init?: RequestInit) =>
        Promise.resolve(
          init?.method === 'PUT'
            ? Response.json(
                {
                  error: 'cannot require single sign-on',
                  code: 'sso_unlinked_accounts',
                  accounts: ['pw@example.com'],
                  bindable: [],
                },
                { status: 409 },
              )
            : Response.json(url.endsWith('/connections') ? [] : {}),
        ),
      ),
    )
    render(
      <QueryClientProvider client={new QueryClient()}>
        <I18nextProvider i18n={i18n}>
          <SSOEnforcementCard settings={settings} />
        </I18nextProvider>
      </QueryClientProvider>,
    )
    await userEvent.click(screen.getByRole('switch'))
    expect(await screen.findByText('pw@example.com')).toBeVisible()
    expect(
      screen.queryByRole('button', { name: /Bind NameID/ }),
    ).not.toBeInTheDocument()
  })
})
