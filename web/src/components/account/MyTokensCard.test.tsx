import { render, screen } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { ReactNode } from 'react'
import { MyTokensCard } from './MyTokensCard'
import settingsEn from '../../locales/en/settings.json'
import recoveryEn from '../../locales/en/accountRecovery.json'
import { createTestQueryClient } from '@/test/testQueryClient'

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['settings', 'accountRecovery'],
  defaultNS: 'settings',
  resources: { en: { settings: settingsEn, accountRecovery: recoveryEn } },
  interpolation: { escapeValue: false },
})

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: ReactNode }) => <a href="/">{children}</a>,
}))
vi.mock('../CreateTokenDialog', () => ({ CreateTokenDialog: () => null }))
vi.mock('./MyTokenRow', () => ({ MyTokenRow: () => <li /> }))
vi.mock('../../hooks/useTokenExpiryPolicy', () => ({
  useTokenExpiryPolicy: () => ({ soonDays: 14, windows: null, grace: null }),
}))

afterEach(() => {
  vi.unstubAllGlobals()
})

function renderWith(count: number) {
  const tokens = Array.from({ length: count }, (_, i) => ({ id: `t${i}` }))
  vi.stubGlobal(
    'fetch',
    vi.fn(() => Promise.resolve(new Response(JSON.stringify(tokens)))),
  )
  render(
    <I18nextProvider i18n={testI18n}>
      <QueryClientProvider client={createTestQueryClient()}>
        <MyTokensCard />
      </QueryClientProvider>
    </I18nextProvider>,
  )
}

describe('MyTokensCard', () => {
  it('says how many tokens the short list leaves out', async () => {
    renderWith(7)
    expect(
      await screen.findByText('2 more tokens are not shown here.'),
    ).toBeInTheDocument()
  })

  it('says nothing when every token fits', async () => {
    renderWith(5)
    await screen.findByText('All tokens and history')
    expect(screen.queryByText(/not shown here/)).not.toBeInTheDocument()
  })
})
