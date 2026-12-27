import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { RecoveryCodesStep } from './RecoveryCodesStep'
import settingsEn from '../../locales/en/settings.json'

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['settings'],
  defaultNS: 'settings',
  resources: { en: { settings: settingsEn } },
  interpolation: { escapeValue: false },
})

vi.mock('@/components/ui/modal-shell', () => ({ ModalFooter: () => null }))

afterEach(() => {
  vi.restoreAllMocks()
})

describe('RecoveryCodesStep', () => {
  it('names the downloaded file after the server', async () => {
    URL.createObjectURL = vi.fn(() => 'blob:x')
    URL.revokeObjectURL = vi.fn()
    let name = ''
    vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(function (
      this: HTMLAnchorElement,
    ) {
      name = this.download
    })
    render(
      <I18nextProvider i18n={testI18n}>
        <RecoveryCodesStep
          codes={['AAAA-BBBB']}
          closeWarning={false}
          confirmLabel="ok"
          onClose={() => {}}
        />
      </I18nextProvider>,
    )
    await userEvent.setup().click(
      screen.getByRole('button', {
        name: settingsEn.accountPage.twoFactor.download,
      }),
    )
    expect(name).toBe(`recovery-codes-${window.location.hostname}.txt`)
  })
})
