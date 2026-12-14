import { beforeEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, render, screen } from '@testing-library/react'
import type { ReactNode } from 'react'
import { QueryClientProvider } from '@tanstack/react-query'
import { createTestQueryClient } from '@/test/testQueryClient'
import { AccessPanel } from './AccessPanel'
import { AccessSuggestionBanner } from './AccessSuggestionBanner'
import type { AccessSetup } from '../../queries/accessSetup'

const mocks = vi.hoisted(() => ({
  root: true,
  apply: vi.fn(),
  update: vi.fn(),
}))

const setup: AccessSetup = {
  mode: 'domain',
  mode_source: 'detected',
  domain: '',
  options: [
    { mode: 'ip', state: 'ready', checks: [], dns_records: [] },
    {
      mode: 'domain',
      state: 'incomplete',
      checks: [
        { id: 'domain', state: 'ok', label: 'Domain', detail: 'a.dev' },
        { id: 'primary_domain', state: 'missing', label: 'P', detail: '' },
      ],
      dns_records: [{ type: 'A', name: 'a.dev', value: '203.0.113.7' }],
    },
    { mode: 'tunnel', state: 'not_set_up', checks: [], dns_records: [] },
  ],
  current: { dashboard_url: '', primary_domain: '', apps_base_domain: '' },
  suggestion: {
    id: 'abc',
    changes: [
      { field: 'primary_domain', from: '', to: 'a.dev', why: 'server text' },
    ],
    notes: [],
    dismissed: false,
  },
}

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children?: ReactNode }) => <a>{children}</a>,
}))
vi.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (k: string) => k }),
}))
vi.mock('../../hooks/useIsRoot', () => ({ useIsRoot: () => mocks.root }))
vi.mock('../../queries/accessSetup', () => ({
  useAccessSetup: () => ({ data: setup, isError: false, refetch: vi.fn() }),
  useUpdateAccessSetup: () => ({ mutate: mocks.update, isPending: false }),
  useApplyAccessSetup: () => ({
    mutate: mocks.apply,
    reset: vi.fn(),
    isPending: false,
    error: null,
  }),
}))
vi.mock('../../hooks/useCopyToClipboard', () => ({
  useCopyToClipboard: () => ({ copied: false, copy: vi.fn() }),
}))
vi.mock('../../queries/serverAddress', () => ({
  useServerAddress: () => ({ data: undefined }),
}))
vi.mock('../../queries/parkedDomains', () => ({
  useParkedDomains: () => ({ data: [] }),
}))
vi.mock('../../queries/proxyIntegration', () => ({
  useProxyIntegration: () => ({ data: { detected: { kind: 'none' } } }),
}))
vi.mock('../../lib/publicIp', () => ({
  usePublicIp: () => ({ ip: '203.0.113.7' }),
}))
vi.mock('../platform/usePlatformStatus', () => ({
  usePlatformStatus: () => ({ httpsOff: true }),
}))
vi.mock('../ProxySetupCard', () => ({ ProxySetupCard: () => null }))
vi.mock('../getStarted/SetupStepHint', () => ({ SetupStepHint: () => null }))
vi.mock('./ReachabilityPill', () => ({ ReachabilityPill: () => null }))
vi.mock('../BrandIcon', () => ({ BrandIcon: () => null }))

beforeEach(() => {
  mocks.root = true
  mocks.apply.mockClear()
})

describe('AccessPanel', () => {
  it('opens the incomplete current way and sets the primary domain', () => {
    render(
      <QueryClientProvider client={createTestQueryClient()}>
        <AccessPanel onAdd={vi.fn()} />
      </QueryClientProvider>,
    )
    expect(screen.getByText('statusBar.enableHttps')).toBeTruthy()
    expect(screen.getByRole('group', { name: 'mode.domain.name' })).toBeTruthy()
    fireEvent.click(screen.getByText('check.primary_domain.fix'))
    fireEvent.click(screen.getByText('apply.confirm'))
    expect(mocks.apply.mock.calls[0]?.[0]).toEqual({ primary_domain: 'a.dev' })
  })

  it('is read only without root', () => {
    mocks.root = false
    render(
      <QueryClientProvider client={createTestQueryClient()}>
        <AccessPanel onAdd={vi.fn()} />
      </QueryClientProvider>,
    )
    expect(screen.queryByText('check.primary_domain.fix')).toBeNull()
    expect(screen.queryByText('choose')).toBeNull()
  })
})

describe('AccessSuggestionBanner', () => {
  it('applies the reviewed suggestion by id after confirm', () => {
    render(<AccessSuggestionBanner />)
    fireEvent.click(screen.getByText('suggestion.apply'))
    expect(mocks.apply).not.toHaveBeenCalled()
    fireEvent.click(screen.getByText('apply.confirm'))
    expect(mocks.apply.mock.calls[0]?.[0]).toEqual({ suggestion_id: 'abc' })
  })

  it('shows no actions without root', () => {
    mocks.root = false
    render(<AccessSuggestionBanner />)
    expect(screen.queryByText('suggestion.apply')).toBeNull()
    expect(screen.queryByText('suggestion.dismiss')).toBeNull()
  })
})
