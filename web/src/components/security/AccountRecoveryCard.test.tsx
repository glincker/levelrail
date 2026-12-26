import { render, screen } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { describe, expect, it, vi } from 'vitest'
import { AccountRecoveryCard } from './AccountRecoveryCard'
import recoveryEn from '../../locales/en/accountRecovery.json'
import commonEn from '../../locales/en/common.json'
import envEditorEn from '../../locales/en/envEditor.json'
import { createTestQueryClient } from '@/test/testQueryClient'
import {
  recoveryKeys,
  type RecoveryStatus,
} from '../../queries/accountRecovery'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children, to }: { children: React.ReactNode; to: string }) => (
    <a href={to}>{children}</a>
  ),
  useRouter: undefined,
}))

vi.mock('../../hooks/useBrand', () => ({
  useBrand: () => ({ Name: 'Acme', BinaryName: 'acme' }),
}))

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['accountRecovery', 'common', 'envEditor'],
  defaultNS: 'accountRecovery',
  resources: {
    en: {
      accountRecovery: recoveryEn,
      common: commonEn,
      envEditor: envEditorEn,
    },
  },
  interpolation: { escapeValue: false },
})

const STATUS: RecoveryStatus = {
  level: 'at_risk',
  email: 'g***@example.com',
  nudge: true,
  paths: [
    {
      id: 'email_delivery',
      scope: 'instance',
      state: 'warn',
      fix: 'send_test_email',
    },
    { id: 'second_admin', scope: 'instance', state: 'ok' },
  ],
  host_commands: [{ name: 'Reset', usage: 'sudo levelrail recover-admin' }],
}

describe('AccountRecoveryCard', () => {
  it('shows the level, one action per broken path and the host commands', () => {
    const qc = createTestQueryClient()
    qc.setQueryData(recoveryKeys.status, STATUS)
    render(
      <I18nextProvider i18n={testI18n}>
        <QueryClientProvider client={qc}>
          <AccountRecoveryCard />
        </QueryClientProvider>
      </I18nextProvider>,
    )
    expect(screen.getByText('At risk')).toBeTruthy()
    expect(
      screen.getAllByRole('button', { name: 'Send test email' }),
    ).toHaveLength(1)
    expect(screen.getByText('If you are locked out')).toBeTruthy()
    expect(
      screen.getByRole('button', { name: 'Show host commands (1)' }),
    ).toBeTruthy()
  })
})
