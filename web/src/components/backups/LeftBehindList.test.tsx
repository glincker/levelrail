import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import backupStorageEn from '../../locales/en/backupStorage.json'
import type { StorageItem } from '../../queries/backupTargetStorage'
import { LeftBehindList } from './LeftBehindList'

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['backupStorage'],
  defaultNS: 'backupStorage',
  resources: { en: { backupStorage: backupStorageEn } },
  interpolation: { escapeValue: false },
})

const item: StorageItem = {
  id: 'i1',
  class: 'failed_delete',
  key: 'pg/pg-1.dump',
  bytes: 5,
  modified: '2026-01-01T00:00:00Z',
  kind: 'database_dump',
  removable: true,
}

const copy: StorageItem = {
  ...item,
  id: 'i2',
  class: 'unknown',
  key: 'pg/pg-2.dump',
  removable: false,
  reason: 'second_copy',
}

afterEach(() => vi.unstubAllGlobals())

describe('LeftBehindList', () => {
  it('offers only failed deletes and asks for the target name', async () => {
    const plan = {
      dry_run: true,
      plan_hash: 'h',
      items: [item],
      outcomes: [],
      freed_bytes: 0,
    }
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response(JSON.stringify(plan)))),
    )
    render(
      <QueryClientProvider client={new QueryClient()}>
        <I18nextProvider i18n={testI18n}>
          <LeftBehindList
            targetId="t1"
            targetName="offsite"
            versioning="Suspended"
            items={[item, copy]}
          />
        </I18nextProvider>
      </QueryClientProvider>,
    )
    expect(
      screen.getByText(/second copy of a backup, never removed here/),
    ).toBeInTheDocument()
    // Only the failed delete can be picked.
    await userEvent.click(screen.getByRole('checkbox'))
    await userEvent.click(
      screen.getByRole('button', { name: 'Delete 1 object' }),
    )
    const remove = await screen.findByRole('button', { name: 'Delete now' })
    expect(remove).toBeDisabled()
    expect(screen.getByText(/Versioning is suspended/)).toBeInTheDocument()
    await userEvent.type(screen.getByRole('textbox'), 'offsite')
    expect(remove).toBeEnabled()
  })
})
