import { render, screen } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { describe, expect, it } from 'vitest'
import { createTestQueryClient } from '@/test/testQueryClient'
import migrationEn from '../locales/en/migration.json'
import type { HubSession } from '../queries/migrationHub'
import { MigrationHubCopy } from './MigrationHubCopy'

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['migration'],
  defaultNS: 'migration',
  resources: { en: { migration: migrationEn } },
  interpolation: { escapeValue: false },
})

const session = {
  id: 's1',
  step: 'verify',
  running: false,
  password_held: true,
  items: [
    {
      source_db: 'shop',
      target_name: 'shop',
      size_bytes: 1,
      selected: true,
      status: 'failed',
      checked: 4,
      mismatched: 1,
      table_counts: [{ name: 'orders', source: 3, target: 2, ok: false }],
    },
  ],
  summary: { selected: 1, verified: 0, failed: 1 },
} as unknown as HubSession

describe('MigrationHubCopy', () => {
  it('states how many tables were checked and differ', () => {
    render(
      <I18nextProvider i18n={testI18n}>
        <QueryClientProvider client={createTestQueryClient()}>
          <MigrationHubCopy session={session} verifyView onNext={() => {}} />
        </QueryClientProvider>
      </I18nextProvider>,
    )
    expect(screen.getByText('4 tables checked, 1 differ')).toBeInTheDocument()
  })
})
