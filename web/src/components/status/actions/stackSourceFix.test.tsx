import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { AttentionItem } from '@/lib/attention'
import type { AttentionFeedItem } from '@/queries/attentionFeed'
import { RefreshPluginSourcesAction } from './RefreshPluginSourcesAction'
import { RefreshStackSyncAction } from './RefreshStackSyncAction'
import { RollbackAfterErrorsAction } from './RollbackAfterErrorsAction'
import { FIX_ACTIONS } from './registry'
import { RotateWebhookAction, WebhookSecretHost } from './RotateWebhookAction'

const refreshStack = vi.fn()
const refreshSource = vi.fn()
const rollback = vi.fn()
let allowed = true
let apply = false
let latestApply = false
let rollbackResult: object | undefined
let environment: { name: string; protected: boolean } | undefined

const release = (n: number, live = false) => ({
  deploy_id: `dep_${n}`,
  image: `web:${n}`,
  live,
  deployed_at: `2026-01-0${n}T00:00:00Z`,
})
let targets: (ReturnType<typeof release> & { last_live_at?: string })[] = [
  release(2, true),
  release(1),
]

vi.mock('react-i18next', async (load) => ({
  ...(await load<typeof import('react-i18next')>()),
  useTranslation: () => ({ t: (key: string) => key }),
}))
vi.mock('@tanstack/react-query', async (load) => ({
  ...(await load<typeof import('@tanstack/react-query')>()),
  useQuery: () => ({
    data: { config: { apply } },
    refetch: () =>
      Promise.resolve({ data: { config: { apply: latestApply } } }),
  }),
}))
vi.mock('@/components/RotateWebhookSecretDialog', () => ({
  RotateWebhookSecretDialog: () => <p>secret dialog</p>,
}))
vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({ can: () => allowed }),
}))
vi.mock('./useRefreshFeed', () => ({ useRefreshFeed: () => vi.fn() }))
vi.mock('@/queries/stackSync', () => ({
  stackSyncQueryOptions: () => ({}),
  useRefreshStackSync: () => ({ mutate: refreshStack, error: null }),
}))
vi.mock('@/queries/pluginMarketplace', () => ({
  useRefreshMarketplace: () => ({ mutate: refreshSource, error: null }),
}))
vi.mock('@/queries/apps', () => ({ appDetailQueryOptions: () => ({}) }))
vi.mock('@/queries/environments', () => ({
  useProtectedEnvironment: () => environment,
}))
vi.mock('@/queries/deployGate', () => ({
  useRollbackTargets: () => ({ data: targets, error: null }),
}))
vi.mock('@/queries/deployControl', () => ({
  useRollbackToDeploy: () => ({
    mutate: rollback,
    reset: vi.fn(),
    error: null,
    isSuccess: rollbackResult !== undefined,
    data: rollbackResult,
  }),
}))

const props = (params: Record<string, string>) => ({
  item: {} as AttentionItem,
  feed: { subject: 'web', params } as unknown as AttentionFeedItem,
})

beforeEach(() => {
  vi.clearAllMocks()
  allowed = true
  apply = false
  latestApply = false
  rollbackResult = undefined
  environment = undefined
  targets = [release(2, true), release(1)]
})

describe('status row fixes', () => {
  it('registers a button for each kind', () => {
    for (const kind of [
      'webhook_rejected',
      'stack_sync_failed',
      'stack_sync_pending',
      'plugin_source_failing',
      'errors_after_deploy',
    ]) {
      expect(FIX_ACTIONS[kind]).toBeDefined()
    }
  })

  it('checks Git again only when a refresh cannot apply', async () => {
    const view = render(<RefreshStackSyncAction {...props({ stack: 'a' })} />)
    fireEvent.click(screen.getByRole('button'))
    await waitFor(() => expect(refreshStack).toHaveBeenCalledTimes(1))
    view.unmount()
    apply = true
    render(<RefreshStackSyncAction {...props({ stack: 'a' })} />)
    expect(screen.queryByRole('button')).toBeNull()
  })

  it('asks first when apply was turned on since the row loaded', async () => {
    latestApply = true
    render(<RefreshStackSyncAction {...props({ stack: 'a' })} />)
    fireEvent.click(screen.getByRole('button'))
    const confirm = await screen.findByRole('button', {
      name: 'stackSync.confirm',
    })
    expect(refreshStack).not.toHaveBeenCalled()
    fireEvent.click(confirm)
    expect(refreshStack).toHaveBeenCalledTimes(1)
  })

  it('keeps the secret dialog when the row goes away', async () => {
    const row = <RotateWebhookAction {...props({ app: 'web' })} key="row" />
    const view = render(<WebhookSecretHost>{row}</WebhookSecretHost>)
    fireEvent.click(screen.getByRole('button'))
    await screen.findByText('secret dialog')
    view.rerender(<WebhookSecretHost>{null}</WebhookSecretHost>)
    expect(screen.getByText('secret dialog')).toBeDefined()
  })

  it('checks the failing plugin source, and only with the ability', () => {
    const view = render(
      <RefreshPluginSourcesAction {...props({ source_id: 's1' })} />,
    )
    fireEvent.click(screen.getByRole('button'))
    expect(refreshSource).toHaveBeenCalledWith('s1', expect.anything())
    view.unmount()
    allowed = false
    render(<RefreshPluginSourcesAction {...props({ source_id: 's1' })} />)
    expect(screen.queryByRole('button')).toBeNull()
  })

  it('rolls back only after confirm, to the previous release', () => {
    render(<RollbackAfterErrorsAction {...props({ name: 'web' })} />)
    fireEvent.click(screen.getByRole('button'))
    expect(rollback).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole('button', { name: 'rollback.button' }))
    expect(rollback).toHaveBeenCalledWith(
      { deployId: 'dep_1', confirm: false },
      expect.anything(),
    )
  })

  it('needs an acknowledgement in a protected environment', () => {
    environment = { name: 'production', protected: true }
    render(<RollbackAfterErrorsAction {...props({ name: 'web' })} />)
    fireEvent.click(screen.getByRole('button'))
    fireEvent.click(screen.getByRole('button', { name: 'rollback.button' }))
    expect(rollback).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole('checkbox'))
    fireEvent.click(screen.getByRole('button', { name: 'rollback.button' }))
    expect(rollback).toHaveBeenCalledWith(
      { deployId: 'dep_1', confirm: true },
      expect.anything(),
    )
  })

  it('offers no rollback without an earlier release', () => {
    targets = [release(2, true)]
    render(<RollbackAfterErrorsAction {...props({ name: 'web' })} />)
    expect(screen.queryByRole('button')).toBeNull()
  })

  it('never offers a release newer than the live one', () => {
    targets = [release(2), release(1, true)]
    render(<RollbackAfterErrorsAction {...props({ name: 'web' })} />)
    expect(screen.queryByRole('button')).toBeNull()
  })

  it('offers the release live just before, not the older bad one', () => {
    targets = [
      { ...release(3, true), last_live_at: '2026-01-04T00:00:00Z' },
      { ...release(2), last_live_at: '2026-01-02T00:00:00Z' },
      { ...release(1), last_live_at: '2026-01-03T00:00:00Z' },
    ]
    render(<RollbackAfterErrorsAction {...props({ name: 'web' })} />)
    fireEvent.click(screen.getByRole('button'))
    fireEvent.click(screen.getByRole('button', { name: 'rollback.button' }))
    expect(rollback).toHaveBeenCalledWith(
      { deployId: 'dep_1', confirm: false },
      expect.anything(),
    )
  })

  it('says a held rollback waits for approval', () => {
    rollbackResult = { pending_approval: {} }
    render(<RollbackAfterErrorsAction {...props({ name: 'web' })} />)
    expect(screen.getByRole('status').textContent).toBe('rollback.pending')
  })
})
