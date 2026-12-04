import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen } from '@testing-library/react'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import signInEn from '../locales/en/signIn.json'
import { sessionLinkFromHash } from '../lib/sessionLinkHash'
import { signInKeys } from '../queries/signIn'
import { SignInOtherWays } from './SignInOtherWays'

vi.mock('../hooks/useBrand', () => ({
  useBrand: () => ({ BinaryName: 'srv', CLIBinaryName: 'srv-cli' }),
}))

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['signIn'],
  defaultNS: 'signIn',
  resources: { en: { signIn: signInEn } },
  interpolation: { escapeValue: false },
})

type DesktopWindow = Window & { __LEVELRAIL_DESKTOP__?: unknown }

function renderWays(emailConfigured: boolean) {
  const client = new QueryClient()
  client.setQueryData(signInKeys.options, {
    code_login: true,
    email_configured: emailConfigured,
  })
  return render(
    <QueryClientProvider client={client}>
      <I18nextProvider i18n={testI18n}>
        <SignInOtherWays />
      </I18nextProvider>
    </QueryClientProvider>,
  )
}

describe('SignInOtherWays', () => {
  afterEach(() => {
    delete (window as DesktopWindow).__LEVELRAIL_DESKTOP__
    window.location.hash = ''
  })

  it('offers the terminal command and no desktop button in a browser', () => {
    renderWays(true)
    expect(screen.getByText(/auth open/)).toBeTruthy()
    expect(screen.queryByRole('button', { name: /mac/i })).toBeNull()
    expect(screen.queryByRole('status')).toBeNull()
  })

  it('asks the desktop app through the fragment and explains missing email', () => {
    ;(window as DesktopWindow).__LEVELRAIL_DESKTOP__ = true
    renderWays(false)
    expect(screen.getByRole('status')).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: /mac/i }))
    expect(window.location.hash).toBe('#lr-desktop-signin')
  })

  it('reads a link only from its own fragment key', () => {
    expect(sessionLinkFromHash('#session_link=abc')).toBe('abc')
    expect(sessionLinkFromHash('#lr-desktop-signin')).toBeUndefined()
  })
})
