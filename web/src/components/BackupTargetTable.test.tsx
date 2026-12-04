import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import settingsEn from '../locales/en/settings.json'
import { createTestQueryClient } from '@/test/testQueryClient'
import { BackupTargetTable } from './BackupTargetTable'

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['settings'],
  defaultNS: 'settings',
  resources: { en: { settings: settingsEn } },
  interpolation: { escapeValue: false },
})

describe('BackupTargetTable drill', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('keeps the delete warning on screen after a drill', async () => {
    const user = userEvent.setup()
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          new Response(
            JSON.stringify({
              ok: true,
              checksum_ok: true,
              delete_allowed: true,
            }),
          ),
        ),
      ),
    )
    render(
      <QueryClientProvider client={createTestQueryClient()}>
        <I18nextProvider i18n={testI18n}>
          <BackupTargetTable
            targets={[
              {
                id: 't1',
                name: 'offsite',
                provider: 's3',
                bucket: 'b',
                created_at: '2026-01-01T00:00:00Z',
              } as never,
            ]}
          />
        </I18nextProvider>
      </QueryClientProvider>,
    )
    await user.click(
      screen.getAllByRole('button', { name: 'Restore drill' })[0]!,
    )
    expect(
      await screen.findByText('"offsite": these credentials can erase backups'),
    ).toBeInTheDocument()
  })
})
