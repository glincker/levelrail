import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import en from '../../locales/en/teams.json'
import { TeamEventsCard } from './TeamEventsCard'

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['teams'],
  defaultNS: 'teams',
  resources: { en: { teams: en } },
  interpolation: { escapeValue: false },
})

afterEach(() => vi.unstubAllGlobals())

describe('TeamEventsCard', () => {
  it('shows a failed load with a retry, never no events', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response('{}', { status: 500 }))),
    )
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })
    render(
      <QueryClientProvider client={client}>
        <I18nextProvider i18n={i18n}>
          <TeamEventsCard teamId="t1" />
        </I18nextProvider>
      </QueryClientProvider>,
    )
    expect(await screen.findByRole('button', { name: /retry/i })).toBeTruthy()
    expect(screen.queryByText(en.events.empty)).toBeNull()
  })
})
