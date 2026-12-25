import { createRef } from 'react'
import { cleanup, fireEvent, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import { ApiError } from '@/lib/apiError'
import { parseProviderHub, type ProviderHub } from '@/lib/providerHub'
import { HubDisconnectDialog, HubUninstallDialog } from './HubConfirmDialogs'
import { activeServerCount, hubActionReason } from './hubActionRules'

const calls = vi.hoisted(() => ({
  disconnect: vi.fn(),
  uninstall: vi.fn(),
  disconnectError: null as Error | null,
}))

vi.mock('@tanstack/react-router', () => ({ useNavigate: () => vi.fn() }))
vi.mock('@/queries/providerHub', () => ({
  useDisconnectProviderHub: () => ({
    isPending: false,
    isError: calls.disconnectError !== null,
    error: calls.disconnectError,
    reset: vi.fn(),
    mutate: calls.disconnect,
  }),
  useUninstallProviderHub: () => ({
    isPending: false,
    isError: true,
    error: new Error('plugin is busy'),
    mutate: calls.uninstall,
  }),
}))

vi.mock('@/queries/pluginUses', () => ({
  usePluginUses: () => ({
    data: {
      channels: [],
      inline_rules: [],
      dns_provider: false,
      servers: [],
      panels: [],
      not_checked: [],
      in_use: false,
      fingerprint: 'abc',
    },
    error: null,
    isFetching: false,
    refetch: vi.fn(),
  }),
}))

function hub(over: Record<string, unknown> = {}): ProviderHub {
  return parseProviderHub({
    provider: { id: 'alibaba', name: 'Alibaba Cloud', links: {} },
    plugin: { installed: true, enabled: true, version: '1', signed: false },
    credential: { stored: true, state: 'ok' },
    servers: { items: [] },
    actions: {
      can_rotate_credential: true,
      can_disconnect: true,
      can_update: true,
      can_uninstall: true,
    },
    ...over,
  })
}

const running = {
  provision_id: 'p1',
  name: 'web-1',
  state: 'running',
  region: 'cn',
  size: 's',
  created_at: new Date().toISOString(),
}

afterEach(() => {
  cleanup()
  vi.clearAllMocks()
  calls.disconnectError = null
})

function mount(node: 'disconnect' | 'uninstall', h: ProviderHub) {
  const Dialog =
    node === 'disconnect' ? HubDisconnectDialog : HubUninstallDialog
  renderWithQueryI18n(
    <Dialog
      hub={h}
      open
      onOpenChange={vi.fn()}
      returnFocusRef={createRef<HTMLElement>()}
    />,
  )
}

describe('hub action reasons', () => {
  it('explains why each action is unavailable', () => {
    expect(hubActionReason(hub(), 'rotate')).toBeNull()
    expect(
      hubActionReason(
        hub({ credential: { stored: false }, actions: {} }),
        'rotate',
      ),
    ).toBe('notConnected')
    expect(hubActionReason(hub({ actions: {} }), 'disconnect')).toBe('readOnly')
    const busy = hub({ servers: { items: [running], active_count: 1 } })
    expect(activeServerCount(busy)).toBe(1)
    expect(hubActionReason(busy, 'uninstall')).toBe('inUse')
  })
})

describe('disconnect dialog', () => {
  it('states what stays and stops and gates on the typed name', () => {
    mount('disconnect', hub())
    expect(screen.getByText(/servers keep running/)).toBeTruthy()
    expect(screen.getByText(/price lookups/)).toBeTruthy()
    const confirm = screen.getByRole<HTMLButtonElement>('button', {
      name: 'Disconnect',
    })
    expect(confirm.disabled).toBe(true)
    fireEvent.change(screen.getByRole('textbox'), {
      target: { value: 'Alibaba Cloud' },
    })
    expect(confirm.disabled).toBe(false)
    fireEvent.click(confirm)
    expect(calls.disconnect).toHaveBeenCalledTimes(1)
  })

  it('shows the refusal and forces the disconnect on the next confirm', () => {
    calls.disconnectError = new ApiError(
      409,
      'backup targets nightly still use this provider',
    )
    mount('disconnect', hub())
    expect(screen.getByText(/backup targets nightly/)).toBeTruthy()
    fireEvent.change(screen.getByRole('textbox'), {
      target: { value: 'Alibaba Cloud' },
    })
    fireEvent.click(screen.getByRole('button', { name: 'Disconnect anyway' }))
    expect(calls.disconnect).toHaveBeenCalledWith(expect.any(Function), true)
  })
})

describe('uninstall dialog', () => {
  it('is blocked with a visible reason while servers use the plugin', () => {
    mount('uninstall', hub({ servers: { items: [running], active_count: 1 } }))
    expect(screen.getByRole('status').textContent).toMatch(/Release them first/)
    fireEvent.change(screen.getByRole('textbox'), {
      target: { value: 'Alibaba Cloud' },
    })
    const confirm = screen.getByRole<HTMLButtonElement>('button', {
      name: 'Uninstall',
    })
    expect(confirm.disabled).toBe(true)
  })

  it('enables after typing the name and shows an inline error with a fix', () => {
    mount('uninstall', hub())
    fireEvent.change(screen.getByRole('textbox'), {
      target: { value: 'Alibaba Cloud' },
    })
    expect(
      screen.getByRole<HTMLButtonElement>('button', { name: 'Uninstall' })
        .disabled,
    ).toBe(false)
    expect(screen.getByText(/plugin is busy.*root access/)).toBeTruthy()
  })
})
