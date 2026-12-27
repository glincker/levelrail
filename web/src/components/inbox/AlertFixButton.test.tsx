import { fireEvent, screen } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { alertFix } from '../../lib/alertFix'
import type { InboxEntry } from '../../lib/inboxEntries'
import { renderWithQuery } from '../../test/renderWithQuery'
import { AlertFixButton } from './AlertFixButton'

const restartMutate = vi.fn()
let allowed = true

vi.mock('./AlertRuleRunButton', () => ({
  AlertRuleRunButton: () => null,
}))
vi.mock('../../queries/apps', () => ({
  useRestartApp: () => ({ mutate: restartMutate, isPending: false }),
}))
vi.mock('@/components/ui/toast', () => ({ toast: { add: vi.fn() } }))
vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({ role: null, can: () => allowed }),
}))
vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children?: React.ReactNode }) => <a>{children}</a>,
}))

function entry(ruleKind: string | undefined, group: string): InboxEntry {
  return {
    id: 'a1',
    kind: 'alert',
    severity: 'critical',
    title: 'Alert firing',
    detail: '',
    href: '/alerts',
    read: false,
    archived: false,
    deletable: true,
    resolved: false,
    groupKey: group,
    ruleKind,
  }
}

beforeEach(() => {
  allowed = true
  restartMutate.mockClear()
})

describe('alertFix mapping', () => {
  it('maps each known kind', () => {
    expect(alertFix(entry('crashloop', 'r|web||x|fired'))).toMatchObject({
      kind: 'action',
      run: 'restartApp',
      destructive: true,
    })
    expect(alertFix(entry('app_unhealthy', 'r|web||x|fired'))?.kind).toBe(
      'action',
    )
    expect(alertFix(entry('deploy_failed', 'r|web||x|fired'))).toMatchObject({
      kind: 'link',
      to: '/apps/$name/deploys',
    })
    expect(alertFix(entry('cert_expiry', 'r|||platform|fired'))).toMatchObject({
      to: '/domains/certificates',
    })
    expect(alertFix(entry('node_offline', 'r||n1|x|fired'))).toMatchObject({
      to: '/nodes/$id',
      params: { id: 'n1' },
    })
  })

  it.each(['app_unhealthy', 'deploy_failed'])(
    'sends platform-wide %s alerts to triage',
    (kind) => {
      expect(alertFix(entry(kind, 'r|||platform|fired'))).toMatchObject({
        kind: 'link',
        to: '/alerts',
      })
    },
  )

  it('keeps the action for a specifically scoped app named platform', () => {
    expect(
      alertFix(entry('app_unhealthy', 'r|platform||service:platform|fired')),
    ).toMatchObject({ kind: 'action', app: 'platform' })
  })

  it('omits certificate actions when the alert is resolved', () => {
    expect(
      alertFix({
        ...entry('cert_expiry', 'r|||platform|resolved'),
        resolved: true,
      }),
    ).toBeNull()
  })

  it('reads the rule to run a backup or a task again', () => {
    expect(
      alertFix(entry('database_backup_stale', 'r|web||x|fired')),
    ).toMatchObject({ run: 'backupDatabase', app: 'web', ruleId: 'r' })
    expect(
      alertFix(entry('scheduled_task_failure', 'r|web||x|fired')),
    ).toMatchObject({ run: 'runTask', ability: 'root' })
    expect(alertFix(entry('backup_failed', 'r|||platform|fired'))).toBeNull()
  })

  it('returns null when the cause is unknown', () => {
    expect(alertFix(entry('threshold', 'r|web||x|fired'))).toBeNull()
    expect(alertFix(entry(undefined, 'r|web||x|fired'))).toBeNull()
    expect(alertFix(entry('crashloop', 'r||n1|x|fired'))).toBeNull()
  })
})

describe('AlertFixButton', () => {
  const crash = entry('crashloop', 'r|web||x|fired')

  it('hides without the ability', () => {
    allowed = false
    renderWithQuery(<AlertFixButton entry={crash} />)
    expect(screen.queryByRole('button')).toBeNull()
  })

  it('renders nothing for an unknown cause', () => {
    renderWithQuery(<AlertFixButton entry={entry('threshold', 'r|web||x|f')} />)
    expect(screen.queryByRole('button')).toBeNull()
  })

  it('confirms before restarting the right app', () => {
    renderWithQuery(<AlertFixButton entry={crash} />)
    fireEvent.click(screen.getByRole('button', { name: /Restart app/ }))
    expect(restartMutate).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole('button', { name: 'Restart' }))
    expect(restartMutate).toHaveBeenCalledWith('web', expect.anything())
  })
})
