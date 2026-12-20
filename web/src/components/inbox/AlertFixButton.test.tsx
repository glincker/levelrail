import { fireEvent, screen } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { alertFix } from '../../lib/alertFix'
import type { InboxEntry } from '../../lib/inboxEntries'
import { renderWithQuery } from '../../test/renderWithQuery'
import { AlertFixButton } from './AlertFixButton'

const restartMutate = vi.fn()
let allowed = true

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
    expect(alertFix(entry('cert_expiry', 'r|web||x|fired'))).toMatchObject({
      to: '/domains/certificates',
    })
    expect(alertFix(entry('node_offline', 'r||n1|x|fired'))).toMatchObject({
      to: '/nodes/$id',
      params: { id: 'n1' },
    })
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
