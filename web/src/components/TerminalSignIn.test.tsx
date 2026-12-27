import i18next from 'i18next'
import { render, screen } from '@testing-library/react'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { describe, expect, it, vi } from 'vitest'
import signInEn from '../locales/en/signIn.json'
import { TerminalSignIn } from './TerminalSignIn'

vi.mock('../hooks/useBrand', () => ({
  useBrand: () => ({ BinaryName: 'srv', CLIBinaryName: 'srv-cli' }),
}))
vi.mock('./ServerAddressNote', () => ({ ServerAddressNote: () => null }))
vi.mock('../lib/serverAddress', () => ({
  useServerBase: () => ({ base: 'http://10.0.0.1:8080', known: true }),
}))

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['signIn'],
  defaultNS: 'signIn',
  resources: { en: { signIn: signInEn } },
  interpolation: { escapeValue: false },
})

describe('TerminalSignIn', () => {
  it('keeps each command whole', () => {
    render(
      <I18nextProvider i18n={testI18n}>
        <TerminalSignIn onBack={vi.fn()} />
      </I18nextProvider>,
    )
    const commands = [...document.querySelectorAll('code')].map(
      (el) => el.textContent,
    )
    expect(commands).toEqual([
      'srv-cli auth open --api-url http://10.0.0.1:8080',
      'srv-cli login --api-url http://10.0.0.1:8080',
    ])
    expect(
      screen.getByRole('button', { name: 'Back to sign in' }),
    ).toBeInTheDocument()
  })
})
