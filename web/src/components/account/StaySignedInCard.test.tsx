import { QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import en from '../../locales/en/staySignedIn.json'
import { createTestQueryClient } from '../../test/testQueryClient'
import { StaySignedInCard } from './StaySignedInCard'

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['staySignedIn'],
  resources: { en: { staySignedIn: en } },
  interpolation: { escapeValue: false },
})

function answer(url: string): unknown {
  if (url.endsWith('/session/status'))
    return { remembered: true, expires_at: '2027-01-30T10:00:00Z' }
  if (url.endsWith('/login-options'))
    return { remember_days: 30, remember_idle: '168h0m0s' }
  if (url.endsWith('/effective'))
    return { idle_timeout: '8h0m0s', max_lifetime: '720h0m0s' }
  return { sessions: [], trusted_devices: [] }
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('StaySignedInCard', () => {
  it('locks the switch while the turn-off is being checked', async () => {
    let asked = false
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL) => {
        const url = input instanceof Request ? input.url : input.toString()
        const body = answer(url) as object
        // The policy read that turnOff waits on never settles.
        if ('sessions' in body && !url.includes('sessions')) {
          asked = true
          return new Promise<Response>(() => {})
        }
        return Promise.resolve(Response.json(body))
      }),
    )
    render(
      <I18nextProvider i18n={i18n}>
        <QueryClientProvider client={createTestQueryClient()}>
          <StaySignedInCard />
        </QueryClientProvider>
      </I18nextProvider>,
    )
    await screen.findByText(/team's policy signs you out after 8 hours/)
    await userEvent.click(screen.getByRole('switch'))
    expect(asked).toBe(true)
    expect(screen.getByRole('switch')).toHaveAttribute('aria-disabled', 'true')
  })

  it('names a stricter team limit and confirms before turning off', async () => {
    const fetchMock = vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      const url = input instanceof Request ? input.url : input.toString()
      return Promise.resolve(
        new Response(JSON.stringify(answer(url)), {
          status: init?.method === 'POST' ? 500 : 200,
        }),
      )
    })
    vi.stubGlobal('fetch', fetchMock)
    render(
      <I18nextProvider i18n={i18n}>
        <QueryClientProvider client={createTestQueryClient()}>
          <StaySignedInCard />
        </QueryClientProvider>
      </I18nextProvider>,
    )
    expect(
      await screen.findByText(/team's policy signs you out after 8 hours/),
    ).toBeInTheDocument()
    expect(screen.getByText(/works only at/)).toBeInTheDocument()
    await userEvent.click(screen.getByRole('switch'))
    expect(await screen.findByText(/may sign you out now/)).toBeInTheDocument()
    expect(
      fetchMock.mock.calls.some(([, init]) => init?.method === 'POST'),
    ).toBe(false)
  })
})
