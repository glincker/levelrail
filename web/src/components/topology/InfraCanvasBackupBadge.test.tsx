import { describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { InfraCanvasBackupBadge } from './InfraCanvasBackupBadge'
import { backupState, scheduleIntervalMs } from '../../lib/canvasBackupState'
import type { ResourceHealth } from '../../types/backupProtection'
import type { ProjectTopologyNode } from '../../types/projectTopology'

vi.mock('@tanstack/react-router', () => ({
  Link: ({
    children,
    title,
    'aria-label': label,
  }: {
    children: React.ReactNode
    title: string
    'aria-label': string
  }) => (
    <a href="/x" title={title} aria-label={label}>
      {children}
    </a>
  ),
}))

const health = vi.hoisted(() => ({
  data: undefined as { resources: unknown[] } | undefined,
  dataUpdatedAt: Date.parse('2026-01-02T12:00:00Z'),
}))
vi.mock('../../queries/backupProtection', () => ({
  useBackupHealth: () => health,
}))

const db = {
  id: 'database:pg',
  kind: 'database',
  label: 'pg',
} as ProjectTopologyNode
const NOW = Date.parse('2026-01-02T12:00:00Z')
const row = (over: Partial<ResourceHealth>): ResourceHealth => ({
  kind: 'database',
  resource_name: 'pg',
  backup_count: 1,
  total_bytes: 1,
  encrypted: false,
  state: 'healthy',
  ...over,
})

describe('backupState', () => {
  it('warns when there is no backup', () => {
    expect(backupState(undefined, NOW).tone).toBe('warning')
  })
  it('is danger when the last attempt failed', () => {
    const r = row({
      last_backup: {
        id: 'a',
        at: '2026-01-02T09:00:00Z',
        status: 'succeeded',
        size_bytes: 1,
      },
      last_attempt: {
        id: 'b',
        at: '2026-01-02T11:00:00Z',
        status: 'failed',
        size_bytes: 0,
      },
    })
    expect(backupState(r, NOW).tone).toBe('danger')
  })
  it('warns once the backup is older than the schedule interval', () => {
    const last = {
      id: 'a',
      at: '2026-01-02T09:00:00Z',
      status: 'succeeded',
      size_bytes: 1,
    }
    expect(
      backupState(row({ last_backup: last, schedule: '0 * * * *' }), NOW).tone,
    ).toBe('warning')
    expect(
      backupState(row({ last_backup: last, schedule: '0 0 * * *' }), NOW).tone,
    ).toBe('success')
  })
  it('reads the interval from the cron gap', () => {
    expect(scheduleIntervalMs('0 * * * *', NOW)).toBe(3_600_000)
    expect(scheduleIntervalMs(undefined, NOW)).toBeNull()
  })
})

describe('InfraCanvasBackupBadge', () => {
  it('shows No backups with a link label', () => {
    health.data = { resources: [] }
    const { getByRole } = renderWithQueryI18n(
      <InfraCanvasBackupBadge node={db} lod="full" />,
    )
    expect(getByRole('link').textContent).toContain('No backups')
  })
  it('hides at compact zoom', () => {
    health.data = { resources: [] }
    const { container } = renderWithQueryI18n(
      <InfraCanvasBackupBadge node={db} lod="compact" />,
    )
    expect(container.firstChild).toBeNull()
  })
})
