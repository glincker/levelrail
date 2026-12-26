import { fireEvent, render, screen } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { describe, expect, it } from 'vitest'
import { RevokeTokenDialog } from './RevokeTokenDialog'
import commonEn from '../locales/en/common.json'
import tokenExpiryEn from '../locales/en/tokenExpiry.json'
import { createTestQueryClient } from '@/test/testQueryClient'
import type { TokenResource } from '../types/token'

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['common', 'tokenExpiry'],
  defaultNS: 'common',
  resources: { en: { common: commonEn, tokenExpiry: tokenExpiryEn } },
  interpolation: { escapeValue: false },
})

const BASE: TokenResource = {
  id: 't1',
  name: 'ci',
  abilities: ['write:sensitive'],
  created_at: '2026-11-01T00:00:00Z',
}

function openDialog(token: TokenResource) {
  render(
    <QueryClientProvider client={createTestQueryClient()}>
      <I18nextProvider i18n={testI18n}>
        <RevokeTokenDialog token={token} />
      </I18nextProvider>
    </QueryClientProvider>,
  )
  fireEvent.click(screen.getByRole('button', { name: 'Revoke' }))
}

describe('RevokeTokenDialog', () => {
  it('says where the token was last used and names its abilities', () => {
    openDialog({
      ...BASE,
      last_used_at: '2026-11-20T10:00:00Z',
      last_ip: '192.0.2.7',
    })
    expect(screen.getByText(/from 192\.0\.2\.7/)).toBeInTheDocument()
    expect(screen.getByText('Abilities: Write sensitive')).toBeInTheDocument()
  })

  it('says so when no use is recorded', () => {
    openDialog(BASE)
    expect(screen.getByText(/No use of this token/)).toBeInTheDocument()
  })
})
