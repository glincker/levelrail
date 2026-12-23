import type { AnchorHTMLAttributes, ReactNode } from 'react'
import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import dashboardEn from '../../locales/en/dashboard.json'
import type { UpdatePreflight, UpdateStatus } from '../../queries/updates'
import { UpdateCardView } from './UpdateCard'

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['dashboard'],
  defaultNS: 'dashboard',
  resources: { en: { dashboard: dashboardEn } },
  interpolation: { escapeValue: false },
})

const navigate = vi.fn()
vi.mock('@tanstack/react-router', () => ({
  Link: ({
    children,
    to,
    ...rest
  }: {
    children?: ReactNode
    to?: string
  } & AnchorHTMLAttributes<HTMLAnchorElement>) => (
    <a
      href={to}
      onClick={(e) => {
        e.preventDefault()
        navigate(to)
      }}
      {...rest}
    >
      {children}
    </a>
  ),
}))

const NOW = Date.parse('2026-12-20T12:00:00Z')
const info: UpdateStatus = {
  current_version: '2.0.0',
  latest_version: '2.1.0',
  update_available: true,
  release_url: null,
  published_at: null,
}
const green: UpdatePreflight = {
  current_version: '2.0.0',
  latest_version: '2.1.0',
  update_available: true,
  release_url: null,
  release_notes: '',
  checks: [{ code: 'a', name: 'A', status: 'ok', message: 'fine' }],
  blocked: false,
  upgrade_command: '',
  rollback_command: '',
}
const fresh = '2026-12-20T10:00:00Z'
const old = '2026-12-17T10:00:00Z'

function show(
  over: Partial<Parameters<typeof UpdateCardView>[0]> = {},
): ReturnType<typeof render> {
  return render(
    <I18nextProvider i18n={i18n}>
      <UpdateCardView
        info={info}
        canUpgrade
        preflight={green}
        lastBackupAt={fresh}
        now={NOW}
        {...over}
      />
    </I18nextProvider>,
  )
}

describe('UpdateCardView', () => {
  it('hides when no update is available', () => {
    show({ info: { ...info, update_available: false } })
    expect(screen.queryByRole('region')).toBeNull()
  })

  it('hides without the upgrade ability', () => {
    show({ canUpgrade: false })
    expect(screen.queryByRole('region')).toBeNull()
  })

  it('shows ready and navigates to the existing upgrade page', () => {
    show()
    expect(screen.getByText('Ready to upgrade')).toBeTruthy()
    fireEvent.click(screen.getByRole('link', { name: 'Upgrade' }))
    expect(navigate).toHaveBeenCalledWith('/settings/updates')
  })

  it('counts warnings', () => {
    show({
      preflight: {
        ...green,
        checks: [
          { code: 'a', name: 'A', status: 'warn', message: 'x' },
          { code: 'b', name: 'B', status: 'warn', message: 'y' },
        ],
      },
    })
    expect(screen.getByText('Warnings: 2')).toBeTruthy()
  })

  it('blocks with the first reason and disables the button', () => {
    show({
      preflight: {
        ...green,
        blocked: true,
        blockers: [
          { code: 'd', name: 'Disk', message: 'Disk full', command: '' },
        ],
      },
    })
    expect(screen.getByText('Blocked: Disk full')).toBeTruthy()
    expect(screen.getByText('Fix the blocker first')).toBeTruthy()
    expect(
      screen.getByRole('button', { name: 'Upgrade' }).hasAttribute('disabled'),
    ).toBe(true)
  })

  it('falls back to a generic sentence when a block has no message', () => {
    show({ preflight: { ...green, blocked: true } })
    expect(
      screen.getByText('Blocked: the update check found a problem'),
    ).toBeTruthy()
  })

  it('warns when the last backup is older than the limit', () => {
    show({ lastBackupAt: old })
    expect(screen.getByText(/Last backup/).getAttribute('data-stale')).toBe(
      'true',
    )
  })

  it('does not warn on a fresh backup', () => {
    show()
    expect(screen.getByText(/Last backup/).getAttribute('data-stale')).toBe(
      'false',
    )
  })
})
