import '@/test/allI18n'
import { renderWithQuery } from '../../test/renderWithQuery'
import type { ReactNode } from 'react'
import { cleanup, fireEvent, screen } from '@testing-library/react'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import backupsEn from '../../locales/en/backups.json'
import { ReadinessSection } from './ReadinessSection'
import { nextStep } from './readinessNextStep'

const trigger = vi.fn()
const data = vi.hoisted(() => ({
  targets: [{ id: 'bkt_1' }] as unknown[],
  code: 'backup_stale',
  failed: false,
  refetch: vi.fn(),
}))

vi.mock('@tanstack/react-router', () => ({
  Link: ({ to, children }: { to: string; children?: ReactNode }) => (
    <a href={to}>{children}</a>
  ),
}))
vi.mock('../../queries/backupReadiness', () => ({
  useBackupReadiness: () => ({
    isError: data.failed,
    error: data.failed ? new Error('boom') : null,
    refetch: data.refetch,
    data: {
      verdict: 'at_risk',
      summary: { total: 1, ready: 0, without_loss_window: 0 },
      resources: [
        {
          kind: 'database',
          name: 'orders',
          verdict: 'at_risk',
          reasons: [{ code: data.code, text: 'old' }],
        },
      ],
    },
  }),
}))
vi.mock('../../queries/backupCoverage', () => ({
  useBackupCoverage: () => ({
    data: {
      targets: data.targets,
      resources: [{ kind: 'database', name: 'orders', target_id: 'bkt_1' }],
    },
  }),
  useProtectAll: () => ({ isPending: false, mutate: vi.fn() }),
}))
vi.mock('../../queries/backupHistory', () => ({
  useTriggerBackup: () => ({ isPending: false, mutate: trigger }),
}))
vi.mock('./ProtectPlanDialog', () => ({ ProtectPlanDialog: () => null }))

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['backups'],
  defaultNS: 'backups',
  resources: { en: { backups: backupsEn } },
  interpolation: { escapeValue: false },
})

function show() {
  renderWithQuery(
    <I18nextProvider i18n={testI18n}>
      <ReadinessSection />
    </I18nextProvider>,
  )
}

afterEach(() => {
  cleanup()
  trigger.mockReset()
  data.targets = [{ id: 'bkt_1' }]
  data.code = 'backup_stale'
  data.failed = false
})

describe('nextStep', () => {
  it('picks the prerequisite step and offers nothing it cannot fix', () => {
    expect(nextStep(['never_verified', 'no_schedule'], true)).toBe('schedule')
    expect(nextStep(['no_off_box', 'never_verified'], true)).toBe('target')
    expect(nextStep(['verify_stale'], true)).toBe('drill')
    expect(nextStep(['verify_stale'], false)).toBe('target')
    expect(nextStep(['key_unconfirmed'], true)).toBeNull()
    expect(nextStep([], false)).toBeNull()
    expect(nextStep(['no_off_box', 'drill_failed'], true)).toBe('drill')
  })
})

describe('ReadinessSection copy figures', () => {
  it('says unknown, never zero, when the server omits them', () => {
    show()
    expect(screen.getByText('Newest local backup: unknown old')).toBeTruthy()
    expect(screen.getByText('Off-server copy behind: unknown')).toBeTruthy()
  })
})

describe('ReadinessSection row action', () => {
  it('points an off-box gap at the other target when one exists', () => {
    data.targets = [{ id: 'bkt_1' }, { id: 'bkt_2' }]
    data.code = 'no_off_box'
    show()
    expect(screen.getByText('Change target or copies')).toBeTruthy()
    expect(screen.queryByText('Add backup target')).toBeNull()
  })

  it('backs up the stale resource to its own target', () => {
    show()
    fireEvent.click(screen.getByRole('button', { name: 'Back up now' }))
    expect(trigger).toHaveBeenCalledWith('bkt_1', expect.anything())
  })

  it('refuses to back up with no target and links to adding one', () => {
    data.targets = []
    show()
    expect(screen.queryByRole('button', { name: 'Back up now' })).toBeNull()
    expect(screen.getByText('Add backup target')).toBeTruthy()
  })
})

describe('ReadinessSection load error', () => {
  it('offers a retry', () => {
    data.failed = true
    show()
    fireEvent.click(screen.getByRole('button', { name: /retry|try again/i }))
    expect(data.refetch).toHaveBeenCalled()
  })
})
