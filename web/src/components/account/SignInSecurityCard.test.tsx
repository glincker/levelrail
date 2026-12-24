import { render, screen, within } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import passkeysEn from '../../locales/en/passkeys.json'
import settingsEn from '../../locales/en/settings.json'

const state = vi.hoisted(() => ({
  hasPassword: true,
  twoFactorFails: false,
  twoFactor: {
    enabled: false,
    recovery_codes_remaining: 0,
    available: true,
  },
  passkeys: [] as { id: string }[],
  passkeysOffered: true,
}))

vi.mock('../../queries/security', () => ({
  useSession: () => ({ data: { has_password: state.hasPassword } }),
}))
vi.mock('../../queries/twoFactor', () => ({
  twoFactorStatusQueryOptions: () => ({
    queryKey: ['2fa'],
    queryFn: () =>
      state.twoFactorFails
        ? Promise.reject(new Error('down'))
        : Promise.resolve(state.twoFactor),
    retry: false,
  }),
}))
vi.mock('../../queries/passkeys', () => ({
  isPasskeySupported: () => true,
  passkeysQueryOptions: () => ({
    queryKey: ['pk'],
    queryFn: () => Promise.resolve(state.passkeys),
  }),
}))
vi.mock('../../queries/signIn', () => ({
  loginOptionsQueryOptions: () => ({
    queryKey: ['login-options'],
    queryFn: () => Promise.resolve({ passkeys: state.passkeysOffered }),
  }),
}))
vi.mock('../../lib/passkeyHost', () => ({
  passkeyBlock: (options: { passkeys?: boolean }) =>
    options.passkeys === false ? 'no_url' : null,
}))
vi.mock('../security/TwoFactorCard', () => ({
  TwoFactorRow: () => <div data-testid="twoFactor" />,
}))
vi.mock('../PasskeysCard', () => ({
  PasskeysRow: () => <div data-testid="passkeys" />,
}))
vi.mock('../ChangePasswordCard', () => ({
  PasswordRow: () => <div data-testid="password" />,
}))
vi.mock('./EmailChangeCard', () => ({ EmailRow: () => null }))
vi.mock('./AccountConnectionsCards', () => ({ LinkedProvidersRow: () => null }))
vi.mock('./UnlinkProviderButton', () => ({
  ACCOUNT_PASSKEYS_ANCHOR: 'passkeys',
  ACCOUNT_PASSWORD_ANCHOR: 'account-password',
}))

import { SignInSecurityCard } from './SignInSecurityCard'

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  resources: { en: { settings: settingsEn, passkeys: passkeysEn } },
  ns: ['settings', 'passkeys'],
  defaultNS: 'settings',
})

function setup() {
  render(
    <QueryClientProvider client={new QueryClient()}>
      <I18nextProvider i18n={i18n}>
        <SignInSecurityCard />
      </I18nextProvider>
    </QueryClientProvider>,
  )
}

function slotOf(row: string) {
  const slot = screen.getByTestId(row).parentElement
  if (!slot) throw new Error(`${row} has no slot`)
  return within(slot)
}

beforeEach(() => {
  state.hasPassword = true
  state.twoFactorFails = false
  state.twoFactor.enabled = false
  state.passkeys = []
  state.passkeysOffered = true
})

describe('SignInSecurityCard', () => {
  it('marks two-factor as the next step while it is off', async () => {
    setup()
    expect(await screen.findByLabelText('1 of 3 protections on')).toBeVisible()
    expect(slotOf('twoFactor').getByText('Next step')).toBeVisible()
    expect(screen.getByText('Basic protection')).toBeVisible()
  })

  it('moves on to passkeys once two-factor is on', async () => {
    state.twoFactor.enabled = true
    setup()
    expect(await screen.findByLabelText('2 of 3 protections on')).toBeVisible()
    expect(slotOf('passkeys').getByText('Next step')).toBeVisible()
    expect(screen.getByText('Good protection')).toBeVisible()
  })

  it('does not hold passkeys against the user when the server cannot offer them', async () => {
    state.twoFactor.enabled = true
    state.passkeysOffered = false
    setup()
    expect(await screen.findByLabelText('2 of 2 protections on')).toBeVisible()
    expect(screen.queryByText('Next step')).toBeNull()
    expect(screen.getByText('Strong protection')).toBeVisible()
    expect(screen.getByText('Optional extra: Passkeys')).toBeVisible()
  })

  it('never reads a failed check as full protection', async () => {
    state.twoFactorFails = true
    state.passkeysOffered = false
    setup()
    expect(await screen.findByText('Protection level unknown')).toBeVisible()
    expect(screen.queryByText('Strong protection')).toBeNull()
  })
})
