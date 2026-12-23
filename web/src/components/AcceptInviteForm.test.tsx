import { QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen } from '@testing-library/react'
import i18next from 'i18next'
import type { ReactNode } from 'react'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import accountEn from '../locales/en/account.json'
import connectSetupEn from '../locales/en/connectSetup.json'
import settingsEn from '../locales/en/settings.json'
import signInEn from '../locales/en/signIn.json'
import { createTestQueryClient } from '@/test/testQueryClient'

vi.mock('@tanstack/react-router', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@tanstack/react-router')>()),
  useNavigate: () => vi.fn(),
  Link: ({ children }: { children: ReactNode }) => (
    <a href="/login">{children}</a>
  ),
}))
vi.mock('../hooks/useBrand', () => ({
  useBrand: () => ({ Name: 'Acme', ShortName: '' }),
}))

import { AcceptInviteForm } from './AcceptInviteForm'

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  defaultNS: 'signIn',
  resources: {
    en: {
      signIn: signInEn,
      account: accountEn,
      connectSetup: connectSetupEn,
      settings: settingsEn,
    },
  },
  interpolation: { escapeValue: false },
})

const PREVIEW = {
  email: 'new@example.com',
  role: 'viewer',
  expires_at: '2030-01-01T00:00:00Z',
}

function renderForm(
  ...replies: [[number, object], ...Array<[number, object]>]
) {
  let call = 0
  const fetchMock = vi.fn(() => {
    const [status, body]: [number, object] =
      replies[Math.min(call++, replies.length - 1)] ?? replies[0]
    return Promise.resolve(new Response(JSON.stringify(body), { status }))
  })
  vi.stubGlobal('fetch', fetchMock)
  render(
    <QueryClientProvider client={createTestQueryClient()}>
      <I18nextProvider i18n={i18n}>
        <AcceptInviteForm token="tok" />
      </I18nextProvider>
    </QueryClientProvider>,
  )
  return fetchMock
}

function type(label: string, value: string) {
  fireEvent.change(screen.getByLabelText(label), { target: { value } })
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('AcceptInviteForm', () => {
  it('shows the account and role, sending the token in the body', async () => {
    const fetchMock = renderForm([200, PREVIEW])
    expect(await screen.findByText('new@example.com')).toBeInTheDocument()
    expect(screen.getByText('Role: Viewer')).toBeInTheDocument()
    expect(
      screen.getByText('Can view apps, logs and metrics'),
    ).toBeInTheDocument()
    expect(fetchMock).toHaveBeenCalledWith(
      '/api/v1/invites/preview',
      expect.objectContaining({ body: '{"token":"tok"}' }),
    )
  })

  it('says a dead invite is unusable before any password is typed', async () => {
    renderForm([404, { error: 'invalid or expired invite' }])
    expect(await screen.findByText(/can't be used/)).toBeInTheDocument()
    expect(screen.queryByLabelText('Password')).not.toBeInTheDocument()
  })

  it('reveals the password and reports whether the two match', async () => {
    renderForm([200, PREVIEW])
    await screen.findByText('new@example.com')
    type('Password', 'abcdefgh1')
    type('Confirm password', 'abc')
    expect(screen.getByText('Passwords do not match yet')).toBeInTheDocument()
    type('Confirm password', 'abcdefgh1')
    expect(screen.getByText('Passwords match')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Show password' }))
    expect(screen.getByLabelText('Password')).toHaveAttribute('type', 'text')
  })

  it('shows the used state when accept finds the invite gone', async () => {
    renderForm([200, PREVIEW], [400, { error: 'invalid or expired invite' }])
    await screen.findByText('new@example.com')
    type('Password', 'abcdefgh1')
    type('Confirm password', 'abcdefgh1')
    fireEvent.click(screen.getByRole('button', { name: 'Accept invite' }))
    expect(await screen.findByText(/already used/)).toBeInTheDocument()
  })
})
