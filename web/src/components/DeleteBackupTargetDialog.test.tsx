import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import storagePartsEn from '../locales/en/storageParts.json'
import { createTestQueryClient } from '@/test/testQueryClient'
import { DeleteBackupTargetDialog } from './DeleteBackupTargetDialog'
import type { BackupTarget } from '../types/backupTarget'

const abilities = vi.hoisted(() => ({ root: false }))
vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({ role: null, can: () => abilities.root }),
}))

const target = { id: 'old', name: 'old bucket' } as BackupTarget

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['storageParts'],
  resources: { en: { storageParts: storagePartsEn } },
  interpolation: { escapeValue: false },
})

function renderDialog(i18n?: typeof testI18n) {
  const dialog = <DeleteBackupTargetDialog target={target} />
  render(
    <QueryClientProvider client={createTestQueryClient()}>
      {i18n ? <I18nextProvider i18n={i18n}>{dialog}</I18nextProvider> : dialog}
    </QueryClientProvider>,
  )
}

describe('DeleteBackupTargetDialog', () => {
  beforeEach(() => {
    abilities.root = false
  })

  it('hides Move schedules from non-root users', () => {
    renderDialog()
    expect(screen.getByRole('button', { name: 'Delete' })).toBeInTheDocument()
    expect(
      screen.queryByRole('button', { name: 'Move schedules' }),
    ).not.toBeInTheDocument()
  })

  it('lists the schedules that use the target before delete', async () => {
    const rows = [
      { kind: 'database', name: 'orders', schedule: '0 3 * * *' },
      { kind: 'database', name: 'idle' },
    ].map((r) => ({ ...r, target_id: 'old' }))
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(new Response(JSON.stringify({ resources: rows }))),
      ),
    )
    renderDialog(testI18n)
    await userEvent.click(screen.getByRole('button', { name: 'Delete' }))
    expect(
      await screen.findByText(/Scheduled backups still use it: orders\./),
    ).toBeInTheDocument()
    vi.unstubAllGlobals()
  })

  it('offers Move schedules to root', () => {
    abilities.root = true
    renderDialog()
    expect(
      screen.getByRole('button', { name: 'Move schedules' }),
    ).toBeInTheDocument()
  })
})
