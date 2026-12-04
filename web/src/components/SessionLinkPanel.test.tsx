import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import i18next from 'i18next'
import type { ReactNode } from 'react'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import commonEn from '../locales/en/common.json'
import signInEn from '../locales/en/signIn.json'
import { SessionLinkPanel } from './SessionLinkPanel'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: ReactNode }) => <a href="/">{children}</a>,
  useNavigate: () => vi.fn(),
  useRouter: () => ({ navigate: vi.fn() }),
}))

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['common', 'signIn'],
  defaultNS: 'common',
  resources: { en: { common: commonEn, signIn: signInEn } },
  interpolation: { escapeValue: false },
})

function serve(preview: object) {
  const fetchMock = vi.fn<
    (url: string, init?: RequestInit) => Promise<Response>
  >((url) =>
    Promise.resolve(
      new Response(
        JSON.stringify(
          url.endsWith('/preview') ? preview : { username: 'a@example.com' },
        ),
        { status: 200 },
      ),
    ),
  )
  vi.stubGlobal('fetch', fetchMock)
  render(
    <QueryClientProvider client={new QueryClient()}>
      <I18nextProvider i18n={testI18n}>
        <SessionLinkPanel token="one-time" />
      </I18nextProvider>
    </QueryClientProvider>,
  )
  return () =>
    fetchMock.mock.calls
      .filter(([url]) => url.endsWith('/consume'))
      .map(([, init]) => JSON.parse(init?.body as string) as object)
}

describe('SessionLinkPanel', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('never redeems a member link without a click', async () => {
    const consumed = serve({
      email: 'a@example.com',
      confirm_required: true,
      different_account: false,
    })
    const button = await screen.findByRole('button', { name: 'Sign in' })
    expect(screen.getByText('Sign in as a@example.com?')).toBeTruthy()
    expect(consumed()).toEqual([])
    fireEvent.click(button)
    await waitFor(() => {
      expect(consumed()).toEqual([
        { token: 'one-time', confirm: true, switch_account: false },
      ])
    })
  })

  it('asks before replacing another account', async () => {
    const consumed = serve({
      email: 'a@example.com',
      confirm_required: false,
      different_account: true,
      current_email: 'me@example.com',
    })
    const button = await screen.findByRole('button', { name: 'Switch account' })
    expect(screen.getByText(/signed in as me@example.com/)).toBeTruthy()
    expect(consumed()).toEqual([])
    fireEvent.click(button)
    await waitFor(() => {
      expect(consumed()).toHaveLength(1)
    })
  })

  it('redeems a server link at once when it replaces nobody', async () => {
    const consumed = serve({
      email: 'a@example.com',
      confirm_required: false,
      different_account: false,
    })
    await waitFor(() => {
      expect(consumed()).toEqual([{ token: 'one-time' }])
    })
  })
})
