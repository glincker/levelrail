import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { jsonResponse } from '@/test/newAppFixtures'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import type { SessionPolicy } from '@/queries/sessionPolicy'
import { TeamPolicyForm } from './TeamPolicyForm'

const INSTANCE = {
  max_lifetime: '24h0m0s',
  idle_timeout: '8h0m0s',
  remember_days: 0,
  remember_idle: '',
  max_concurrent_sessions: 0,
  expiry_notice: '5m0s',
  sources: {},
  live_sessions: 1,
  live_people: 1,
}

const POLICY: SessionPolicy = {
  team_id: 'org_default',
  team_name: 'Default',
  idle_timeout: '30m',
  max_lifetime: '8h',
  ip_allowlist: [],
  require_mfa: true,
  max_concurrent_sessions: 2,
  on_limit: 'evict_oldest',
  updated_by: 'root@example.com',
  updated_at: '2026-10-10T09:30:00Z',
}

function setup() {
  const fetchMock = vi.fn((url: string, init?: RequestInit) => {
    if (init?.method === 'PUT') return Promise.resolve(jsonResponse({}))
    return Promise.resolve(
      jsonResponse(
        url.endsWith('/impact')
          ? { members: 4, without_second_factor: 3, known: true }
          : INSTANCE,
      ),
    )
  })
  vi.stubGlobal('fetch', fetchMock)
  renderWithQueryI18n(
    <TeamPolicyForm
      teamId="org_default"
      address="203.0.113.7"
      onDone={vi.fn()}
    />,
  )
  const saved = () => {
    const call = fetchMock.mock.calls.find(([, init]) => init?.method === 'PUT')
    const body = call?.[1]?.body
    return typeof body === 'string' ? (JSON.parse(body) as unknown) : null
  }
  return { saved }
}

afterEach(() => vi.unstubAllGlobals())

describe('TeamPolicyForm', () => {
  it('fills every field from a profile and says what people will get', async () => {
    const { saved } = setup()
    expect(screen.getByRole('radio', { name: /Balanced/ })).toBeChecked()
    await userEvent.click(screen.getByRole('radio', { name: /Strict/ }))
    expect(
      screen.getByText(/after 30 minutes without activity, or 8 hours/),
    ).toBeInTheDocument()
    expect(await screen.findByText(/3 of 4 members/)).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Save policy' }))
    await waitFor(() =>
      expect(saved()).toEqual({
        idle_timeout: '30m',
        max_lifetime: '8h',
        max_concurrent_sessions: 2,
        on_limit: 'evict_oldest',
        require_mfa: true,
        ip_allowlist: [],
      }),
    )
  })

  it('shows the shorter instance limit instead of a promise it cannot keep', async () => {
    setup()
    expect(
      await screen.findByText(/The limits for everyone are shorter/),
    ).toBeInTheDocument()
    expect(screen.getByText(/or 24 hours after sign-in/)).toBeInTheDocument()
  })

  it('warns before a network list locks the reader out, and fixes it in one tap', async () => {
    setup()
    await userEvent.click(
      screen.getByRole('button', { name: 'Add private network 10.0.0.0/8' }),
    )
    expect(screen.getByRole('alert')).toHaveTextContent('203.0.113.7')
    await userEvent.click(
      screen.getByRole('button', { name: /Add my address/ }),
    )
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  })

  it('blocks saving a custom value out of range', async () => {
    setup()
    const idle = screen.getByRole('group', { name: /Idle timeout/ })
    const custom = idle.querySelector<HTMLInputElement>(
      'label:last-of-type input',
    )
    if (!custom) throw new Error('no custom choice')
    await userEvent.click(custom)
    const amount = screen.getByRole('spinbutton', {
      name: 'Idle timeout: amount',
    })
    await userEvent.clear(amount)
    expect(screen.getByRole('button', { name: 'Save policy' })).toBeDisabled()
    await userEvent.type(amount, '6')
    expect(screen.getByRole('button', { name: 'Save policy' })).toBeEnabled()
  })

  it('asks before removing a team policy', async () => {
    const fetchMock = vi.fn<
      (url: string, init?: RequestInit) => Promise<Response>
    >(() => Promise.resolve(jsonResponse(INSTANCE)))
    vi.stubGlobal('fetch', fetchMock)
    renderWithQueryI18n(
      <TeamPolicyForm
        teamId="org_default"
        address="203.0.113.7"
        onDone={vi.fn()}
        policy={POLICY}
      />,
    )
    const removed = () =>
      fetchMock.mock.calls.filter(([, init]) => init?.method === 'DELETE')
    await userEvent.click(screen.getByRole('button', { name: 'Remove policy' }))
    const dialog = screen.getByRole('dialog')
    expect(removed()).toHaveLength(0)
    await userEvent.click(
      within(dialog).getByRole('button', { name: 'Remove policy' }),
    )
    await waitFor(() => expect(removed()).toHaveLength(1))
  })
})
