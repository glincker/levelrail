import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { TwoFactorRow } from './TwoFactorCard'
import settingsEn from '../../locales/en/settings.json'
import nudgeEn from '../../locales/en/twoFactorNudge.json'
import { createTestQueryClient } from '@/test/testQueryClient'

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['settings', 'twoFactorNudge'],
  defaultNS: 'settings',
  resources: { en: { settings: settingsEn, twoFactorNudge: nudgeEn } },
  interpolation: { escapeValue: false },
})

vi.mock('./QrCode', () => ({ QrCode: () => null }))
vi.mock('../../hooks/useBrand', () => ({
  useBrand: () => ({ Name: 'Levelrail', ShortName: 'L', LogoSVG: '' }),
}))

afterEach(() => {
  vi.unstubAllGlobals()
  window.history.replaceState(null, '', '/')
})

function renderRow() {
  render(
    <I18nextProvider i18n={testI18n}>
      <QueryClientProvider client={createTestQueryClient()}>
        <TwoFactorRow id="two-factor" />
      </QueryClientProvider>
    </I18nextProvider>,
  )
}

describe('TwoFactorCard', () => {
  it('keeps the recovery codes up after status turns enabled and warns on close', async () => {
    let enabled = false
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) => {
        let body: unknown = { enabled, recovery_codes_remaining: 1 }
        if (url.endsWith('/setup'))
          body = { secret: 'S', provisioning_uri: 'otpauth://x' }
        if (url.endsWith('/confirm')) {
          enabled = true
          body = { recovery_codes: ['AAAA-BBBB'] }
        }
        return Promise.resolve(new Response(JSON.stringify(body)))
      }),
    )
    const user = userEvent.setup()
    renderRow()
    await user.click(
      await screen.findByRole('button', { name: /enable two-factor/i }),
    )
    await user.click(await screen.findByRole('button', { name: 'Continue' }))
    await user.type(
      await screen.findByLabelText(/code from your authenticator/i),
      '123456',
    )
    await user.click(screen.getByRole('button', { name: /verify and enable/i }))
    await screen.findByText(/1 recovery code left/i)
    expect(await screen.findByText('AAAA-BBBB')).toBeInTheDocument()
    await user.keyboard('{Escape}')
    expect(
      screen.getByText(/will not be shown again\. copy/i),
    ).toBeInTheDocument()
    expect(screen.getByText('AAAA-BBBB')).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: /i have saved/i }))
    expect(screen.queryByText('AAAA-BBBB')).not.toBeInTheDocument()
  })

  function stubStatus(enabled: boolean) {
    const fetchMock = vi.fn((url: string) =>
      Promise.resolve(
        new Response(
          JSON.stringify(
            url.endsWith('/setup')
              ? { secret: 'S', provisioning_uri: 'otpauth://x' }
              : { enabled, available: true, recovery_codes_remaining: 1 },
          ),
        ),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    return () =>
      fetchMock.mock.calls.filter(([url]) => url.endsWith('/setup')).length
  }

  it('deep link opens the intro and creates one secret only after Continue', async () => {
    window.history.replaceState(null, '', '/settings/account#two-factor')
    const setups = stubStatus(false)
    const user = userEvent.setup()
    renderRow()
    const next = await screen.findByRole('button', { name: 'Continue' })
    expect(
      screen.getByRole('img', { name: 'Google Authenticator' }),
    ).toBeInTheDocument()
    expect(setups()).toBe(0)

    await user.click(next)
    expect(
      await screen.findByLabelText(/code from your authenticator/i),
    ).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Back' }))
    await user.click(await screen.findByRole('button', { name: 'Continue' }))
    expect(
      await screen.findByLabelText(/code from your authenticator/i),
    ).toBeInTheDocument()
    expect(setups()).toBe(1)
  })

  it.each([
    ['without the deep link', '', false],
    ['when already enabled', '#two-factor', true],
  ])('stays closed %s', async (_name, hash, enabled) => {
    window.history.replaceState(null, '', `/settings/account${hash}`)
    stubStatus(enabled)
    renderRow()
    await screen.findByText(enabled ? /1 recovery code/i : /^off$/i)
    await new Promise((r) => setTimeout(r, 50))
    expect(screen.queryByRole('dialog')).toBeNull()
  })
})
