import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import probeEn from '../locales/en/backupProbe.json'
import settingsEn from '../locales/en/settings.json'
import { createTestQueryClient } from '@/test/testQueryClient'
import type { BackupTarget } from '../types/backupTarget'
import { BackupProbeButton } from './BackupProbeButton'

vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({ role: 'admin', can: () => true }),
}))

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['settings', 'backupProbe'],
  defaultNS: 'settings',
  resources: { en: { settings: settingsEn, backupProbe: probeEn } },
  interpolation: { escapeValue: false },
})

async function probe(body: unknown) {
  vi.stubGlobal(
    'fetch',
    vi.fn(() => Promise.resolve(new Response(JSON.stringify(body)))),
  )
  render(
    <QueryClientProvider client={createTestQueryClient()}>
      <I18nextProvider i18n={testI18n}>
        <BackupProbeButton
          target={{ id: 't1', name: 'offsite' } as BackupTarget}
          onPassed={vi.fn()}
          onFailed={vi.fn()}
        />
      </I18nextProvider>
    </QueryClientProvider>,
  )
  await userEvent.click(screen.getByRole('button', { name: 'Test connection' }))
}

describe('BackupProbeButton', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('shows latency and free space', async () => {
    await probe({ ok: true, latency_ms: 42, free_bytes: 0 })
    expect(await screen.findByText('42 ms, 0 B free')).toBeTruthy()
  })

  it('shows latency alone when the target reports no free space', async () => {
    await probe({ ok: true, latency_ms: 42 })
    expect(await screen.findByText('42 ms')).toBeTruthy()
  })
})
