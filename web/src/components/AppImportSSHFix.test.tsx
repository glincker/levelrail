import { render, screen } from '@testing-library/react'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { describe, expect, it } from 'vitest'
import { AppImportSSHFix } from './AppImportSSHFix'
import migrationEn from '../locales/en/migration.json'
import newAppEn from '../locales/en/newApp.json'

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['migration', 'newApp'],
  defaultNS: 'migration',
  resources: { en: { migration: migrationEn, newApp: newAppEn } },
  interpolation: { escapeValue: false },
})

describe('AppImportSSHFix', () => {
  it('shows the CLI fix command and copy button without opening anything', () => {
    render(
      <I18nextProvider i18n={testI18n}>
        <AppImportSSHFix
          result={{ ok: false, kind: 'socket_permission' }}
          busy={false}
          currentSocket="/var/run/docker.sock"
          onRecheck={() => undefined}
          onUseFingerprint={() => undefined}
          onUseSocket={() => undefined}
          onAllowPrivate={() => undefined}
        />
      </I18nextProvider>,
    )
    expect(screen.getByText('sudo usermod -aG docker USER')).toBeInTheDocument()
    expect(
      screen.getByRole('button', { name: newAppEn.upload.copy }),
    ).toBeInTheDocument()
  })
})
