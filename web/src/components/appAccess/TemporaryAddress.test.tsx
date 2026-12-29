import type { ReactNode } from 'react'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { TemporaryAddress } from './TemporaryAddress'
import accessEn from '../../locales/en/appAccess.json'
import { createTestQueryClient } from '@/test/testQueryClient'

vi.mock('@tanstack/react-router', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@tanstack/react-router')>()
  return {
    ...actual,
    Link: ({ children }: { children?: ReactNode }) => (
      <a href="/domains">{children}</a>
    ),
  }
})

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['appAccess'],
  defaultNS: 'appAccess',
  resources: { en: { appAccess: accessEn } },
  interpolation: { escapeValue: false },
})

function mockFetch(enabled: boolean) {
  const fetch = vi.fn((_input: string, init?: RequestInit) =>
    Promise.resolve(
      new Response(
        JSON.stringify({ enabled: init?.method ? false : enabled }),
        {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        },
      ),
    ),
  )
  vi.stubGlobal('fetch', fetch)
  return fetch
}

function renderIt(temporary: boolean, ownDomain = false) {
  return render(
    <QueryClientProvider client={createTestQueryClient()}>
      <I18nextProvider i18n={testI18n}>
        <TemporaryAddress
          appName="a"
          temporary={temporary}
          ownDomain={ownDomain}
        />
      </I18nextProvider>
    </QueryClientProvider>,
  )
}

afterEach(() => vi.unstubAllGlobals())

describe('TemporaryAddress', () => {
  it('asks before removing the automatic address', async () => {
    const fetch = mockFetch(true)
    renderIt(true)
    expect(screen.getByText('Temporary')).toBeTruthy()
    await userEvent.click(screen.getByRole('button', { name: 'Remove' }))
    expect(fetch.mock.calls.some(([, init]) => init?.method === 'PUT')).toBe(
      false,
    )
    const buttons = screen.getAllByRole('button', { name: 'Remove' })
    await userEvent.click(buttons[buttons.length - 1]!)
    await waitFor(() =>
      expect(
        fetch.mock.calls.some(([, init]) => init?.body === '{"enabled":false}'),
      ).toBe(true),
    )
  })

  it('offers to turn it on when off', async () => {
    mockFetch(false)
    renderIt(false)
    expect(await screen.findByRole('button', { name: 'Turn on' })).toBeTruthy()
  })

  it('offers to turn it on beside an own domain', async () => {
    mockFetch(false)
    renderIt(false, true)
    expect(await screen.findByRole('button', { name: 'Turn on' })).toBeTruthy()
  })

  it('renders nothing beside an own domain while enabled', async () => {
    const fetch = mockFetch(true)
    const { container } = renderIt(false, true)
    await waitFor(() => expect(fetch).toHaveBeenCalled())
    expect(container.textContent).toBe('')
  })
})
