import type { ReactNode } from 'react'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type {
  ControlPlaneDr,
  RecoveryRehearsal,
  RehearsalStatus,
} from '../../queries/controlPlaneDr'
import { AllI18n } from '../../test/allI18n'
import { createTestQueryClient } from '@/test/testQueryClient'
import { RehearsalPanel } from './RehearsalPanel'

const mocks = vi.hoisted(() => ({
  root: true,
  toast: vi.fn(),
}))

vi.mock('@/hooks/useIsRoot', () => ({
  useRootAnswer: () => ({ root: mocks.root, failed: false, retry: vi.fn() }),
}))
vi.mock('@/components/ui/toast', () => ({ toast: { add: mocks.toast } }))
vi.mock('@/components/HelpLink', () => ({
  HelpLink: ({ label }: { label: string }) => <span>{label}</span>,
}))
vi.mock('@tanstack/react-router', () => ({
  Link: ({ to, children }: { to: string; children?: ReactNode }) => (
    <a href={to}>{children}</a>
  ),
}))

const status: ControlPlaneDr = {
  enabled: true,
  configured: true,
  target_id: 'bkt_1',
  install_id: 'inst-1',
  recipients: ['age1abc'],
  schedule: '0 2 * * *',
  drill_schedule: '0 5 * * 0',
  retain_daily: 7,
  retain_weekly: 4,
  retain_monthly: 6,
  escrow_target_id: '',
  last_drill: { ok: true, partial: false, detail: '', duration_ms: 1 },
  drill_identity_configured: true,
  backup_running: false,
  drill_running: false,
  checklist: {
    destination_chosen: true,
    recipient_set: true,
    escrow_acknowledged: true,
    drill_passed: true,
  },
  warnings: [],
}

const finished: RecoveryRehearsal = {
  id: 'gd-1',
  state: 'failed',
  started_at: '2026-12-01T03:00:00Z',
  finished_at: '2026-12-01T03:01:00Z',
  steps: [
    { name: 'preflight', status: 'fail', reason: 'no_backup', duration_ms: 10 },
    { name: 'restore_drill', status: 'skipped', duration_ms: 0 },
    { name: 'rehydrate_plan', status: 'fail', detail: 'old', duration_ms: 5 },
  ],
  measured_rto_seconds: 60,
}

const fetchMock = vi.fn()

function json(body: unknown, code = 200): Response {
  return new Response(JSON.stringify(body), {
    status: code,
    headers: { 'Content-Type': 'application/json' },
  })
}

function serve(rehearsal: RehearsalStatus | Response, post?: Response) {
  fetchMock.mockImplementation((url: string, init?: RequestInit) => {
    if (init?.method === 'POST') {
      return Promise.resolve(post ?? json({ started: true }, 202))
    }
    if (url.includes('/restore-plan')) {
      return Promise.resolve(
        json({
          ready: true,
          backup: { key: 'k', created_at: '', size_bytes: 2048 },
          steps: [],
          warnings: [],
          binary_name: 'cli',
        }),
      )
    }
    return Promise.resolve(
      rehearsal instanceof Response ? rehearsal.clone() : json(rehearsal),
    )
  })
}

function renderPanel() {
  return render(
    <AllI18n>
      <QueryClientProvider client={createTestQueryClient()}>
        <RehearsalPanel status={status} settingsId="dr-settings" />
      </QueryClientProvider>
    </AllI18n>,
  )
}

describe('RehearsalPanel', () => {
  beforeEach(() => {
    mocks.root = true
    mocks.toast.mockReset()
    fetchMock.mockReset()
    vi.stubGlobal('fetch', fetchMock)
  })
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('says what the run downloads and starts it only after confirming', async () => {
    const user = userEvent.setup()
    serve({ running: false })
    renderPanel()
    expect(
      await screen.findByText('No rehearsal has run yet.'),
    ).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Run a rehearsal' }))
    expect(await screen.findByText(/2\.0 KiB/)).toBeInTheDocument()
    const posts = () =>
      fetchMock.mock.calls.filter(
        (c) => (c[1] as RequestInit | undefined)?.method === 'POST',
      )
    expect(posts()).toHaveLength(0)
    await user.click(
      within(screen.getByRole('dialog')).getByRole('button', {
        name: 'Run a rehearsal',
      }),
    )
    await waitFor(() => {
      expect(posts()).toHaveLength(1)
    })
  })

  it('gives a failed step its fix, and an old or skipped step none', async () => {
    serve({ running: false, report: finished })
    renderPanel()
    expect(
      await screen.findByRole('button', { name: 'Back up now' }),
    ).toBeEnabled()
    expect(screen.getByText('Not checked')).toBeInTheDocument()
    expect(screen.getByText('old')).toBeInTheDocument()
    // Run again plus the one fix.
    expect(screen.getAllByRole('button')).toHaveLength(2)
  })

  it('hides the button from a member but keeps the report', async () => {
    mocks.root = false
    serve({ running: false, report: finished })
    renderPanel()
    expect(
      await screen.findByText('Only a root user can start a rehearsal.'),
    ).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Run again' })).toBeNull()
    expect(
      screen.getByText('Find a backup and check the key'),
    ).toBeInTheDocument()
  })

  it('picks up a running rehearsal after a reload', async () => {
    serve({
      running: true,
      report: finished,
      current: {
        ...finished,
        id: 'gd-2',
        state: 'running',
        steps: [],
        current_step: 'restore_drill',
      },
    })
    renderPanel()
    expect(
      await screen.findByText('Now: Restore the newest backup'),
    ).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Run again' })).toBeDisabled()
  })

  it('shows a run cut off by a restart as interrupted', async () => {
    serve({
      running: false,
      current: { ...finished, state: 'interrupted', steps: [] },
    })
    renderPanel()
    expect(
      await screen.findByText('The last rehearsal was interrupted'),
    ).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Run again' })).toBeEnabled()
  })

  it('treats 409 as already running', async () => {
    const user = userEvent.setup()
    serve({ running: false }, json({ error: 'busy' }, 409))
    renderPanel()
    await user.click(
      await screen.findByRole('button', { name: 'Run a rehearsal' }),
    )
    await user.click(
      within(await screen.findByRole('dialog')).getByRole('button', {
        name: 'Run a rehearsal',
      }),
    )
    await waitFor(() => {
      expect(mocks.toast).toHaveBeenCalledWith(
        expect.objectContaining({ title: 'A rehearsal is already running.' }),
      )
    })
  })

  it('renders nothing for a caller who may not read it', async () => {
    serve(json({ error: 'demo' }, 403))
    const { container } = renderPanel()
    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalled()
    })
    expect(container).toBeEmptyDOMElement()
  })
})
