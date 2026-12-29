import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import accountEn from '../locales/en/account.json'
import commonEn from '../locales/en/common.json'
import loginLinksEn from '../locales/en/loginLinks.json'
import signInEn from '../locales/en/signIn.json'
import { LoginLinkPanel } from './LoginLinkPanel'
import { createTestQueryClient } from '@/test/testQueryClient'
import { BrandContext } from '@/lib/brandContext'
import type { Brand } from '@/types/brand'

vi.mock('@tanstack/react-router', () => ({
  useNavigate: () => vi.fn(),
  useRouter: () => ({ history: { push: vi.fn() } }),
  Link: ({ children }: { children: React.ReactNode }) => <a>{children}</a>,
}))

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['loginLinks', 'signIn', 'account', 'common'],
  defaultNS: 'common',
  resources: {
    en: {
      loginLinks: loginLinksEn,
      signIn: signInEn,
      account: accountEn,
      common: commonEn,
    },
  },
  interpolation: { escapeValue: false },
})

afterEach(() => {
  vi.unstubAllGlobals()
})

function json(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })
}

const preview = {
  email: 'new@example.com',
  different_account: false,
  role: 'instance_admin',
  expires_at: new Date(Date.now() + 120_000).toISOString(),
}

function renderPanel(respond: (body: string) => Response) {
  vi.stubGlobal(
    'fetch',
    vi.fn((input: string, init?: RequestInit) => {
      if (input !== '/api/v1/auth/login-links/redeem') {
        return Promise.resolve(json({}))
      }
      return Promise.resolve(
        respond(typeof init?.body === 'string' ? init.body : ''),
      )
    }),
  )
  return render(
    <QueryClientProvider client={createTestQueryClient()}>
      <BrandContext.Provider value={{ BinaryName: 'testcli' } as Brand}>
        <I18nextProvider i18n={testI18n}>
          <LoginLinkPanel token="tok" />
        </I18nextProvider>
      </BrandContext.Provider>
    </QueryClientProvider>,
  )
}

describe('LoginLinkPanel', () => {
  it('shows who, where and how long, then asks for the second factor', async () => {
    renderPanel((body) =>
      body.includes('preview')
        ? json(preview)
        : json({ mfa_required: true, mfa_token: 'm1' }),
    )

    expect(await screen.findByText('new@example.com')).toBeInTheDocument()
    expect(screen.getByText('Instance admin')).toBeInTheDocument()
    expect(screen.getByText(window.location.host)).toBeInTheDocument()
    expect(screen.getByText(/^(2:00|1:5\d)$/)).toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: 'Sign in' }))
    expect(
      await screen.findByLabelText(signInEn.twoFactor.codeLabel),
    ).toBeInTheDocument()
  })

  it('names both accounts when switching', async () => {
    renderPanel(() =>
      json({
        ...preview,
        different_account: true,
        current_email: 'old@example.com',
      }),
    )

    expect(await screen.findByText('old@example.com')).toBeInTheDocument()
    expect(screen.getByText('new@example.com')).toBeInTheDocument()
    expect(
      screen.getByRole('button', { name: 'Switch account' }),
    ).toBeInTheDocument()
  })

  it('explains a refused link and gives the command for a new one', async () => {
    renderPanel(() => json({ error: 'invalid or expired login link' }, 401))

    expect(
      await screen.findByRole('heading', {
        name: 'This link no longer works',
      }),
    ).toBeInTheDocument()
    expect(document.querySelector('code')).toHaveTextContent(
      `auth login-link --api-url ${window.location.origin}`,
    )
    expect(screen.getByText('Back to sign in')).toBeInTheDocument()
  })
})
