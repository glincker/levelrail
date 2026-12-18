import type { AnchorHTMLAttributes, ReactNode } from 'react'
import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import recoveryEn from '../../locales/en/recovery.json'
import { RecoveryChip } from './RecoveryChip'

const targets = vi.hoisted(() => ({ data: [{ id: 't' }] as unknown[] }))
const ready = { isPending: false, isError: false, data: {} }
vi.mock('@tanstack/react-query', () => ({ useQuery: () => ready }))
vi.mock('../../hooks/useIsRoot', () => ({ useIsRoot: () => true }))
vi.mock('../../queries/backupReadiness', () => ({
  useBackupReadiness: () => ({ ...ready, data: { summary: { total: 2 } } }),
}))
vi.mock('../../queries/controlPlaneDr', () => ({
  useControlPlaneDr: () => ready,
}))
vi.mock('../../queries/resilience', () => ({
  useResilienceReport: () => ready,
}))
vi.mock('../../queries/rehydrate', () => ({ useRehydrateReport: () => ready }))
vi.mock('../../queries/users', () => ({ userListQueryOptions: () => ({}) }))
vi.mock('../../queries/backupTargets', () => ({
  useBackupTargetsOptional: () => ({ data: targets.data }),
}))
vi.mock('./recoveryVerdict', () => ({
  deriveRecovery: () => ({
    state: 'gaps',
    unchecked: [],
    gaps: [{ kind: 'resource', fix: 'fix', rank: 1 }],
  }),
}))
vi.mock('../backups/ProtectPlanDialog', () => ({
  ProtectPlanDialog: () => <div role="dialog">plan</div>,
}))
vi.mock('@tanstack/react-router', () => ({
  Link: ({
    children,
    to,
    ...rest
  }: {
    children?: ReactNode
    to?: string
  } & AnchorHTMLAttributes<HTMLAnchorElement>) => (
    <a href={to} {...rest}>
      {children}
    </a>
  ),
}))

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['recovery'],
  defaultNS: 'recovery',
  resources: { en: { recovery: recoveryEn } },
  interpolation: { escapeValue: false },
})

function show() {
  render(
    <I18nextProvider i18n={i18n}>
      <RecoveryChip />
    </I18nextProvider>,
  )
}

describe('RecoveryChip', () => {
  it('opens the fix plan dialog from the rail', () => {
    show()
    fireEvent.click(screen.getByRole('button', { name: 'Fix backups' }))
    expect(screen.getByRole('dialog')).toBeTruthy()
  })

  it('points at adding a target when none exists', () => {
    targets.data = []
    show()
    const link = screen.getByRole('link', { name: recoveryEn.action.addTarget })
    expect(link.getAttribute('href')).toBe('/settings/backup-targets')
  })
})
