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

function renderWays(onUseCode?: () => void) {
  const client = new QueryClient()
  client.setQueryData(signInKeys.options, { code_login: true })
  return render(
    <QueryClientProvider client={client}>
      <I18nextProvider i18n={testI18n}>
        <SignInOtherWays onUseCode={onUseCode} />
      </I18nextProvider>
    </QueryClientProvider>,
  )
}

describe('SignInOtherWays', () => {
  afterEach(() => {
    delete (window as DesktopWindow).__LEVELRAIL_DESKTOP__
    window.location.hash = ''
  })

  it('shows no command until the terminal option is opened', () => {
    renderWays()
    expect(screen.queryByText(/auth open/)).toBeNull()
    expect(screen.queryByRole('button', { name: 'Use a code' })).toBeNull()
    const toggle = screen.getByRole('button', { name: 'Use your terminal' })
    fireEvent.click(toggle)
    expect(toggle).toHaveAttribute('aria-expanded', 'true')
    const origin = window.location.origin
    // Highlighting splits a command into spans, so read the block's text.
    const commands = [...document.querySelectorAll('code')].map(
      (el) => el.textContent,
    )
    expect(commands).toContain(`srv-cli auth open --api-url ${origin}`)
    expect(commands).toContain(`srv-cli login --api-url ${origin}`)
  })

  it('offers a code only when given one, and asks the desktop app', () => {
    ;(window as DesktopWindow).__LEVELRAIL_DESKTOP__ = true
    const onUseCode = vi.fn()
    renderWays(onUseCode)
    fireEvent.click(screen.getByRole('button', { name: 'Use a code' }))
    expect(onUseCode).toHaveBeenCalled()
    fireEvent.click(screen.getByRole('button', { name: /mac/i }))
    expect(window.location.hash).toBe('#lr-desktop-signin')
  })

  it('reads a link only from its own fragment key', () => {
    expect(sessionLinkFromHash('#session_link=abc')).toBe('abc')
    expect(sessionLinkFromHash('#lr-desktop-signin')).toBeUndefined()
  })
})
