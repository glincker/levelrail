import { render, screen } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { describe, expect, it } from 'vitest'
import { TokenRowItem } from './TokenRowItem'
import networksEn from '../../locales/en/tokenNetworks.json'
import tokenListEn from '../../locales/en/tokenList.json'
import settingsEn from '../../locales/en/settings.json'
import commonEn from '../../locales/en/common.json'
import tokenExpiryEn from '../../locales/en/tokenExpiry.json'
import { createTestQueryClient } from '@/test/testQueryClient'
import type { ServedToken } from '../../types/tokenList'

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['tokenList', 'settings', 'tokenNetworks', 'common', 'tokenExpiry'],
  defaultNS: 'tokenList',
  resources: {
    en: {
      tokenList: tokenListEn,
      settings: settingsEn,
      tokenNetworks: networksEn,
      common: commonEn,
      tokenExpiry: tokenExpiryEn,
    },
  },
  interpolation: { escapeValue: false },
})

const BASE: ServedToken = {
  id: 't1',
  name: 'ci',
  abilities: ['read'],
  created_at: '2026-11-01T00:00:00Z',
  status: 'active',
}

function renderRow(token: ServedToken) {
  return render(
    <QueryClientProvider client={createTestQueryClient()}>
      <I18nextProvider i18n={testI18n}>
        <ul>
          <TokenRowItem
            token={token}
            selected={false}
            onSelect={() => {}}
            onRotate={() => {}}
            now={Date.parse('2026-12-01T00:00:00Z')}
            soonDays={14}
          />
        </ul>
      </I18nextProvider>
    </QueryClientProvider>,
  )
}

describe('TokenRowItem expiry and abilities', () => {
  it('warns on a token close to expiry and names its abilities', () => {
    renderRow({
      ...BASE,
      abilities: ['read:sensitive'],
      expires_at: '2026-12-04T00:00:00Z',
    })
    expect(screen.getByText('Expires soon')).toBeInTheDocument()
    expect(screen.getByText('Read sensitive')).toBeInTheDocument()
  })
})

describe('TokenRowItem networks', () => {
  it('badges a limited token and lists its networks in the title', () => {
    renderRow({ ...BASE, allowed_networks: ['10.0.0.0/8', '192.0.2.1'] })
    expect(screen.getByText('Networks: 2')).toHaveAttribute(
      'title',
      'Only works from: 10.0.0.0/8, 192.0.2.1',
    )
    expect(
      screen.getByRole('button', { name: 'Edit allowed networks for ci' }),
    ).toBeInTheDocument()
  })

  it('shows no badge on an unlimited token but still offers the edit', () => {
    renderRow(BASE)
    expect(screen.queryByText(/^Networks:/)).toBeNull()
    expect(
      screen.getByRole('button', { name: 'Edit allowed networks for ci' }),
    ).toBeInTheDocument()
  })

  it('hides the edit on a revoked token', () => {
    renderRow({ ...BASE, status: 'revoked' })
    expect(
      screen.queryByRole('button', { name: 'Edit allowed networks for ci' }),
    ).toBeNull()
  })
})
