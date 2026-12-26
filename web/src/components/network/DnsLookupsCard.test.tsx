import type { ReactNode } from 'react'
import { render, screen } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { createTestQueryClient } from '@/test/testQueryClient'
import network from '../../locales/en/network.json'
import { DnsLookupsCard } from './DnsLookupsCard'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children?: ReactNode }) => <a href="#x">{children}</a>,
}))

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['network'],
  resources: { en: { network } },
  interpolation: { escapeValue: false },
})

function renderCard(body: unknown) {
  vi.stubGlobal(
    'fetch',
    vi.fn(() =>
      Promise.resolve({
        ok: true,
        status: 200,
        json: () => Promise.resolve(body),
      } as Response),
    ),
  )
  render(
    <QueryClientProvider client={createTestQueryClient()}>
      <I18nextProvider i18n={i18n}>
        <DnsLookupsCard />
      </I18nextProvider>
    </QueryClientProvider>,
  )
}

const total = { app: 'total', queries: 0, nxdomain: 0, refused: 0 }

afterEach(() => vi.unstubAllGlobals())

describe('DnsLookupsCard', () => {
  it('says when recording is off', async () => {
    renderCard({ enabled: false, privacy: 'names_only', apps: null, total })
    expect(await screen.findByText(/recording is off/)).toBeTruthy()
  })

  it('names the apps with failing lookups', async () => {
    renderCard({
      enabled: true,
      privacy: 'counters_only',
      apps: [{ app: 'web', queries: 9, nxdomain: 2, refused: 0 }],
      total,
    })
    expect(await screen.findByText('Failing lookups: web')).toBeTruthy()
  })
})
