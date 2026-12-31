import { cleanup, render, screen } from '@testing-library/react'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import extensionsEn from '../../locales/en/extensions.json'
import { CredentialDraftRow } from './CredentialDraftRow'

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['extensions'],
  defaultNS: 'extensions',
  resources: { en: { extensions: extensionsEn } },
})

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

describe('CredentialDraftRow', () => {
  it('hides timed choices without HTTPS and says why', () => {
    vi.stubGlobal('isSecureContext', false)
    render(
      <I18nextProvider i18n={i18n}>
        <CredentialDraftRow
          choice={30}
          onChoice={vi.fn()}
          restoredMinutes={null}
          onClear={vi.fn()}
        />
      </I18nextProvider>,
    )
    expect(screen.queryByRole('button', { name: '30 min' })).toBeNull()
    expect(screen.getByText('Timed drafts need HTTPS.')).toBeTruthy()
    expect(
      screen
        .getByRole('button', { name: 'Until I close this tab' })
        .getAttribute('aria-pressed'),
    ).toBe('true')
  })
})
