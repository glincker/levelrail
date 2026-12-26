import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { expect, it, vi } from 'vitest'
import en from '../locales/en/settings.json'
import { OAuthProviderForm } from './OAuthProviderForm'

vi.mock('../lib/serverAddress', () => ({
  useServerBase: () => ({ base: 'https://hub.example.com' }),
}))

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['settings'],
  defaultNS: 'settings',
  resources: { en: { settings: en } },
  interpolation: { escapeValue: false },
})

it('shows the allowed domain while the restriction is closed', () => {
  render(
    <QueryClientProvider client={new QueryClient()}>
      <I18nextProvider i18n={i18n}>
        <OAuthProviderForm
          settings={{
            provider: 'github',
            enabled: false,
            has_client_secret: false,
            allowed_email_domain: 'example.com',
          }}
          label="GitHub"
          guided={{ submitLabel: 'Save', onSaved: () => undefined }}
        />
      </I18nextProvider>
    </QueryClientProvider>,
  )
  expect(screen.getByText('Allowed email domain: example.com')).toBeTruthy()
  expect(
    screen.getByRole('button', { name: en.oauthPage.restrict.edit }),
  ).toHaveAttribute('aria-expanded', 'false')
})
