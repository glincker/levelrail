import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { commandText } from '@/test/commandText'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import updatesEn from '../../locales/en/updates.json'
import dashboardEn from '../../locales/en/dashboard.json'
import { UpgradePreflight } from './UpgradePreflight'
import type { UpdatePreflight } from '../../queries/updates'
import { createTestQueryClient } from '@/test/testQueryClient'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ to, children }: { to: string; children: React.ReactNode }) => (
    <a href={to}>{children}</a>
  ),
}))

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['updates', 'dashboard'],
  defaultNS: 'updates',
  resources: { en: { updates: updatesEn, dashboard: dashboardEn } },
  interpolation: { escapeValue: false },
})

const base: UpdatePreflight = {
  current_version: 'v1.0.0',
  latest_version: 'v1.1.0',
  update_available: true,
  release_url: null,
  release_notes: 'Fixes things',
  checks: [
    {
      code: 'disk_space',
      name: 'Free disk space',
      status: 'ok',
      message: '9 GiB free',
    },
  ],
  blocked: false,
  upgrade_command: 'sh -s upgrade',
  rollback_command: 'restore-snapshot --list',
}

function renderWith(data: UpdatePreflight) {
  vi.stubGlobal(
    'fetch',
    vi.fn(() =>
      Promise.resolve({
        ok: true,
        status: 200,
        json: () => Promise.resolve(data),
      }),
    ),
  )
  const qc = createTestQueryClient()
  return render(
    <I18nextProvider i18n={testI18n}>
      <QueryClientProvider client={qc}>
        <UpgradePreflight />
      </QueryClientProvider>
    </I18nextProvider>,
  )
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('UpgradePreflight', () => {
  it('points a Mac VM at the app instead of a server command', async () => {
    renderWith({
      ...base,
      install_kind: 'mac_vm',
      upgrade_command: 'levelrail-cli vm upgrade',
      rollback_command: '',
    })
    expect(
      await screen.findByText(updatesEn.preflight.local.mac_vm),
    ).toBeInTheDocument()
    expect(
      screen.queryByText(updatesEn.preflight.rollbackCommand),
    ).not.toBeInTheDocument()
  })

  it('shows checks and the copyable command when an update is available', async () => {
    renderWith(base)
    expect(await screen.findByText('Free disk space')).toBeInTheDocument()
    expect(screen.getByText('Pass')).toBeInTheDocument()
    expect(screen.getByText(commandText('sh -s upgrade'))).toBeInTheDocument()
    expect(screen.getByText('Fixes things')).toBeInTheDocument()
  })

  it('copies the plain command although the display is highlighted', async () => {
    const writeText = vi.fn().mockResolvedValue(undefined)
    renderWith(base)
    await screen.findByText(commandText('sh -s upgrade'))
    // user-event installs its own clipboard on setup, so stub after it.
    const user = userEvent.setup()
    Object.defineProperty(navigator, 'clipboard', {
      value: { writeText },
      configurable: true,
    })
    const block = screen.getByText(commandText('sh -s upgrade')).closest('div')
    await user.click(
      within(block as HTMLElement).getByRole('button', { name: /copy/i }),
    )
    expect(writeText).toHaveBeenCalledWith('sh -s upgrade')
  })

  it('hides the command and explains when blocked', async () => {
    renderWith({
      ...base,
      blocked: true,
      checks: [
        {
          code: 'docker_engine',
          name: 'Docker Engine version',
          status: 'fail',
          message: 'known bad',
        },
      ],
    })
    expect(await screen.findByText('Blocked')).toBeInTheDocument()
    expect(screen.getByText(/Upgrade blocked/)).toBeInTheDocument()
    expect(screen.queryByText('sh -s upgrade')).not.toBeInTheDocument()
  })

  it('links a disk space blocker to disk clean up', async () => {
    renderWith({
      ...base,
      blocked: true,
      blockers: [
        {
          code: 'disk_space',
          name: 'Disk',
          message: 'almost full',
          command: 'levelrail-cli doctor disk',
        },
      ],
    })
    expect(
      await screen.findByRole('link', { name: 'Free up disk space' }),
    ).toHaveAttribute('href', '/settings/cleanup')
  })

  it('shows plain retry copy and no terminal command while the trust root downloads', async () => {
    renderWith({
      ...base,
      checks: [
        {
          code: 'release_verifier',
          name: 'Release signature verification',
          status: 'warn',
          message:
            'Checking the release signature needs one download from Sigstore. Retrying automatically.',
          hint: 'This clears on its own once the server can reach Sigstore. You can also re-check.',
          fix: { action: 'recheck' },
        },
      ],
    })
    expect(
      await screen.findByText(/one download from Sigstore/),
    ).toBeInTheDocument()
    expect(screen.queryByText(/cosign/i)).not.toBeInTheDocument()
    expect(
      screen.getAllByRole('button', { name: 'Re-check' }).length,
    ).toBeGreaterThan(0)
  })

  it('shows a ready verifier without any fix', async () => {
    renderWith({
      ...base,
      checks: [
        {
          code: 'release_verifier',
          name: 'Release signature verification',
          status: 'ok',
          message: 'Release signatures are verified by this server.',
        },
      ],
    })
    expect(
      await screen.findByText('Release signature verification'),
    ).toBeInTheDocument()
    expect(screen.queryByText(/cosign/i)).not.toBeInTheDocument()
  })
})

const rootState = vi.hoisted(() => ({ root: true }))
vi.mock('../../hooks/useIsRoot', () => ({
  useIsRoot: () => rootState.root,
}))

const DAY_MS = 24 * 3_600_000

function renderWithBackup(lastBackupAt: string | undefined) {
  const backupNow = vi.fn()
  vi.stubGlobal(
    'fetch',
    vi.fn((input: string, init?: RequestInit) => {
      backupNow(input, init?.method)
      const body = input.includes('control-plane-dr')
        ? { last_backup_at: lastBackupAt }
        : input.includes('backup-now')
          ? { preflight: base }
          : base
      return Promise.resolve({
        ok: true,
        status: 200,
        json: () => Promise.resolve(body),
      })
    }),
  )
  const qc = createTestQueryClient()
  render(
    <I18nextProvider i18n={testI18n}>
      <QueryClientProvider client={qc}>
        <UpgradePreflight />
      </QueryClientProvider>
    </I18nextProvider>,
  )
  return { backupNow }
}

describe('UpgradePreflight backup age row', () => {
  afterEach(() => {
    rootState.root = true
  })

  it('shows a stale backup age with a back up now button', async () => {
    renderWithBackup(new Date(Date.now() - 2 * DAY_MS).toISOString())
    expect(await screen.findByText(/Last backup/)).toBeInTheDocument()
    expect(
      screen.getByRole('button', { name: 'Back up now' }),
    ).toBeInTheDocument()
  })

  it('shows a fresh backup age without the button', async () => {
    renderWithBackup(new Date(Date.now() - 3_600_000).toISOString())
    expect(await screen.findByText(/Last backup/)).toBeInTheDocument()
    expect(
      screen.queryByRole('button', { name: 'Back up now' }),
    ).not.toBeInTheDocument()
  })

  it('shows No backup yet with the button when the date is missing', async () => {
    renderWithBackup(undefined)
    expect(await screen.findByText('No backup yet')).toBeInTheDocument()
    expect(
      screen.getByRole('button', { name: 'Back up now' }),
    ).toBeInTheDocument()
  })

  it('hides the button without the root ability but keeps the age', async () => {
    rootState.root = false
    renderWithBackup(new Date(Date.now() - 2 * DAY_MS).toISOString())
    expect(await screen.findByText(/Last backup/)).toBeInTheDocument()
    expect(
      screen.queryByRole('button', { name: 'Back up now' }),
    ).not.toBeInTheDocument()
  })

  it('calls the existing backup-now endpoint on click', async () => {
    const user = userEvent.setup()
    const { backupNow } = renderWithBackup(undefined)
    await user.click(await screen.findByRole('button', { name: 'Back up now' }))
    expect(backupNow).toHaveBeenCalledWith('/api/v1/updates/backup-now', 'POST')
  })
})
