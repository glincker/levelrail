import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import backupKeysEn from '../locales/en/backupKeys.json'
import backupsEn from '../locales/en/backups.json'
import { createTestQueryClient } from '@/test/testQueryClient'
import {
  BorrowedKeyBadge,
  SetOwnKeysButton,
  UseSavedKeyButton,
} from './BackupTargetOwnKeys'
import type { BackupTarget } from '../types/backupTarget'

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['backups', 'backupKeys'],
  defaultNS: 'backups',
  resources: { en: { backups: backupsEn, backupKeys: backupKeysEn } },
  interpolation: { escapeValue: false },
})

const borrowed: BackupTarget = {
  id: 't1',
  name: 'offsite',
  provider: 'aws',
  region: 'eu-west-1',
  bucket: 'b',
  created_at: '2026-01-01T00:00:00Z',
  encrypt_dumps: false,
  uses_connection: true,
  connection_ref: 'cloudaccount:prod',
}

function renderTarget(target: BackupTarget, onSaved?: () => void) {
  render(
    <QueryClientProvider client={createTestQueryClient()}>
      <I18nextProvider i18n={testI18n}>
        <BorrowedKeyBadge target={target} targets={[target]} />
        <SetOwnKeysButton target={target} onSaved={onSaved} />
        <UseSavedKeyButton target={target} onSaved={onSaved} />
      </I18nextProvider>
    </QueryClientProvider>,
  )
}

describe('BackupTargetOwnKeys', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('marks the source and saves a key pair with the unchanged destination', async () => {
    const user = userEvent.setup()
    const fetchMock = vi.fn<typeof fetch>(() =>
      Promise.resolve(new Response(JSON.stringify(borrowed))),
    )
    vi.stubGlobal('fetch', fetchMock)
    const onSaved = vi.fn()
    renderTarget(borrowed, onSaved)

    expect(screen.getByText('Key from cloud account prod')).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Set own keys' }))
    await user.type(await screen.findByLabelText('Access key ID'), 'AKIA1')
    await user.type(screen.getByLabelText('Secret access key'), 'sk')
    await user.click(screen.getByRole('button', { name: 'Save keys' }))
    await waitFor(() => {
      expect(onSaved).toHaveBeenCalled()
    })

    const [url, init] = fetchMock.mock.calls[0]!
    expect(url).toBe('/api/v1/backup-targets/t1')
    expect(init?.method).toBe('PUT')
    expect(JSON.parse(init?.body as string)).toEqual({
      name: 'offsite',
      provider: 'aws',
      region: 'eu-west-1',
      bucket: 'b',
      access_key_id: 'AKIA1',
      secret_access_key: 'sk',
    })
  })

  it('switches to a saved key and shows the server refusal', async () => {
    const user = userEvent.setup()
    const refusal = 'this target lends its key to: copy'
    const fetchMock = vi.fn<typeof fetch>((_url, init) =>
      Promise.resolve(
        init?.method === 'PUT'
          ? new Response(JSON.stringify({ error: refusal }), { status: 409 })
          : new Response(
              JSON.stringify({
                mode: 'as_is',
                candidates: [
                  {
                    ref: 'cloudaccount:new',
                    label: 'new account',
                    owner_label: 'new account',
                    warnings: [],
                    preselected: false,
                  },
                ],
              }),
            ),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    renderTarget({ ...borrowed, uses_connection: false })

    await user.click(screen.getByRole('button', { name: 'Use saved key' }))
    await user.click(await screen.findByLabelText('new account'))
    await user.click(screen.getByRole('button', { name: 'Use this key' }))

    expect(await screen.findByRole('alert')).toHaveTextContent(refusal)
    const init = fetchMock.mock.calls.find((c) => c[1]?.method === 'PUT')?.[1]
    expect(JSON.parse(init?.body as string)).toMatchObject({
      use_connection: 'cloudaccount:new',
    })
  })

  it('shows no borrowed key marks for a target with its own key', () => {
    renderTarget({ ...borrowed, uses_connection: false })
    expect(
      screen.queryByRole('button', { name: 'Set own keys' }),
    ).not.toBeInTheDocument()
    expect(screen.queryByText(/Key from/)).not.toBeInTheDocument()
  })
})
