import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import type { ReactNode } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import backupKeysEn from '../locales/en/backupKeys.json'
import settingsEn from '../locales/en/settings.json'
import { createTestQueryClient } from '@/test/testQueryClient'
import { BackupTargetTable } from './BackupTargetTable'
import { lastWrittenTo } from './targetUsage'

// The recovery panel links to another page and guards leaving mid-run.
vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: ReactNode }) => <a href="/">{children}</a>,
  useBlocker: () => ({ status: 'idle' }),
}))

vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({ role: 'admin', can: () => true }),
}))

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['settings', 'backupKeys'],
  defaultNS: 'settings',
  resources: { en: { settings: settingsEn, backupKeys: backupKeysEn } },
  interpolation: { escapeValue: false },
})

describe('lastWrittenTo', () => {
  it('takes the newest backup whose primary copy is on the target', () => {
    const row = (at: string, id: string) =>
      ({
        last_backup_at: at,
        places: [{ target_id: id, role: 'primary', status: 'succeeded' }],
      }) as never
    const rows = [
      row('2026-01-01T00:00:00Z', 't1'),
      row('2026-03-01T00:00:00Z', 't2'),
      row('2026-02-01T00:00:00Z', 't1'),
    ]
    expect(lastWrittenTo(rows, 't1')).toBe('2026-02-01T00:00:00Z')
    expect(lastWrittenTo(rows, 't3')).toBeUndefined()
  })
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

  it('keeps a running recovery on screen when a later test fails', async () => {
    const user = userEvent.setup()
    const json = (body: unknown, status = 200) =>
      new Response(JSON.stringify(body), { status })
    const row = (id: string, status: string, started_at: string) => ({
      id,
      status,
      target_id: 't1',
      started_at,
    })
    let rows = [row('a1', 'failed', '2026-01-01T00:00:00Z')]
    let tests = 0
    let testFails = false
    let finish: () => void = () => undefined
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string, init?: RequestInit) => {
        // The button probes; the recovery panel still runs the plain test.
        if (url.endsWith('/probe') || url.endsWith('/test')) {
          tests += 1
          if (testFails) {
            return Promise.resolve(json({ error: 'bad key' }, 400))
          }
          return Promise.resolve(
            url.endsWith('/probe')
              ? json({ ok: true, latency_ms: 1 })
              : new Response(null, { status: 204 }),
          )
        }
        if (url.endsWith('/coverage')) {
          return Promise.resolve(
            json({ resources: [{ kind: 'database', name: 'a' }] }),
          )
        }
        if (init?.method === 'POST') {
          return new Promise<Response>((resolve) => {
            finish = () => {
              const next = row('a2', 'succeeded', '2026-01-02T00:00:00Z')
              rows = [next, ...rows]
              resolve(json(next, 202))
            }
          })
        }
        return Promise.resolve(json(url.includes('/backups') ? rows : []))
      }),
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
      screen.getAllByRole('button', { name: 'Test connection' })[0]!,
    )
    await user.click(
      await screen.findByRole('button', { name: 'Back them up now' }),
    )
    expect(await screen.findByText('backing up')).toBeInTheDocument()

    testFails = true
    const before = tests
    await user.click(
      screen.getAllByRole('button', { name: 'Test connection' })[0]!,
    )
    // The button's own test, then the check of the panel that stays.
    await waitFor(() => {
      expect(tests).toBe(before + 2)
    })
    expect(screen.getByText('backing up')).toBeInTheDocument()
    finish()
    expect(await screen.findByText('backed up')).toBeInTheDocument()
  })

  it('checks for failed backups only after a passed test', async () => {
    const user = userEvent.setup()
    const fetchMock = vi.fn((url: string) => {
      if (url.endsWith('/probe')) {
        return Promise.resolve(
          new Response(JSON.stringify({ ok: true, latency_ms: 1 })),
        )
      }
      if (url.endsWith('/test')) {
        return Promise.resolve(new Response(null, { status: 204 }))
      }
      const body = url.endsWith('/coverage') ? { resources: [] } : []
      return Promise.resolve(new Response(JSON.stringify(body)))
    })
    vi.stubGlobal('fetch', fetchMock)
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
    const panelTest = '/api/v1/backup-targets/t1/test'
    expect(fetchMock).not.toHaveBeenCalledWith(panelTest, expect.anything())
    await user.click(
      screen.getAllByRole('button', { name: 'Test connection' })[0]!,
    )
    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalledWith(panelTest, expect.anything())
    })
  })
})
