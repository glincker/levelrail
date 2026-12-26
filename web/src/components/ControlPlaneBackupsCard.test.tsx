import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { toast } from '@/components/ui/toast'
import { ControlPlaneBackupsCard } from './ControlPlaneBackupsCard'
import { SettingsPage } from './settingsKit/settingsPage'
import { AllI18n } from '../test/allI18n'
import { createTestQueryClient } from '@/test/testQueryClient'

vi.mock('@/components/ui/toast', () => ({
  toast: { add: vi.fn() },
}))

const backup = {
  name: 'levelrail-20260923T030000Z.db',
  size_bytes: 2048,
  created_at: '2026-09-23T03:00:00Z',
  sha256: 'abcdef0123456789abcdef',
}

function json(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })
}

function renderCard() {
  const qc = createTestQueryClient()
  return render(
    <AllI18n>
      <QueryClientProvider client={qc}>
        <ControlPlaneBackupsCard />
      </QueryClientProvider>
    </AllI18n>,
  )
}

// The status endpoint returns an object, every other read here is a list.
const idleStatus = { retain: 7, schedule_off: false }
const reply = (url: string, list: unknown): Response =>
  json(url.endsWith('/status') ? idleStatus : list)

describe('ControlPlaneBackupsCard', () => {
  const fetchMock = vi.fn()

  beforeEach(() => {
    fetchMock.mockReset()
    vi.stubGlobal('fetch', fetchMock)
  })
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('lists backups with a download link and the master key notice', async () => {
    fetchMock.mockImplementation((url: string) =>
      Promise.resolve(reply(url, [backup])),
    )
    renderCard()
    expect(await screen.findByText(backup.name)).toBeTruthy()
    expect(screen.getByText('abcdef012345')).toBeTruthy()
    expect(screen.getByText(/master key is not included/i)).toBeTruthy()
    const link = screen.getByText('Download').closest('a') as HTMLAnchorElement
    expect(link.getAttribute('href')).toBe(
      `/api/v1/system/backups/${backup.name}/download`,
    )
  })

  it('quotes the live retention count in the footer', async () => {
    fetchMock.mockImplementation((url: string) =>
      Promise.resolve(
        url.endsWith('/status')
          ? json({ retain: 5, schedule_off: false })
          : json([backup]),
      ),
    )
    renderCard()
    expect(
      await screen.findByText(/Scheduled snapshots kept: 5\./),
    ).toBeTruthy()
    expect(screen.queryByText(/newest 7/i)).toBeNull()
  })

  it('shows never verified, then verifies with POST and toasts the result', async () => {
    fetchMock.mockImplementation((url: string, init?: RequestInit) =>
      Promise.resolve(
        init?.method === 'POST'
          ? json({
              name: backup.name,
              ok: true,
              checks: [{ name: 'checksum', ok: true, detail: 'match' }],
              verified_at: '2026-09-24T00:00:00Z',
            })
          : reply(url, [backup]),
      ),
    )
    renderCard()
    expect(await screen.findByText(/never verified/i)).toBeTruthy()
    await userEvent.click(screen.getByRole('button', { name: /^verify$/i }))
    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalledWith(
        `/api/v1/system/backups/${backup.name}/verify`,
        { method: 'POST' },
      )
    })
    await waitFor(() => {
      expect(toast.add).toHaveBeenCalledWith({
        title: 'Backup verified.',
        type: 'success',
      })
    })
  })

  it('shows a failed verification badge and toasts the failing detail', async () => {
    const failed = {
      ...backup,
      verified_at: '2026-09-24T00:00:00Z',
      verified_ok: false,
    }
    fetchMock.mockImplementation((url: string, init?: RequestInit) =>
      Promise.resolve(
        init?.method === 'POST'
          ? json({
              name: backup.name,
              ok: false,
              checks: [{ name: 'checksum', ok: false, detail: 'mismatch' }],
              verified_at: '2026-09-24T00:00:00Z',
            })
          : reply(url, [failed]),
      ),
    )
    renderCard()
    expect(await screen.findByText(/verification failed/i)).toBeTruthy()
    await userEvent.click(screen.getByRole('button', { name: /^verify$/i }))
    await waitFor(() => {
      expect(toast.add).toHaveBeenCalledWith({
        title: 'Verification failed: mismatch',
        type: 'error',
      })
    })
  })

  it('shows the scheduler status with the low disk skip and retention', async () => {
    fetchMock.mockImplementation((url: string) =>
      Promise.resolve(
        url.endsWith('/status')
          ? json({
              last_ok_at: '2026-09-23T03:00:00Z',
              last_skip_at: '2026-09-24T03:00:00Z',
              last_skip: 'only 100 MB free, need 600 MB',
              retain: 5,
              schedule_off: false,
            })
          : json([backup]),
      ),
    )
    renderCard()
    expect(
      await screen.findByText('only 100 MB free, need 600 MB'),
    ).toBeTruthy()
    expect(screen.getByText('5')).toBeTruthy()
  })

  it('says how old the newest backup is while collapsed', async () => {
    fetchMock.mockImplementation((url: string) =>
      Promise.resolve(reply(url, [backup])),
    )
    render(
      <AllI18n>
        <QueryClientProvider client={createTestQueryClient()}>
          <SettingsPage pageKey="test">
            <ControlPlaneBackupsCard />
          </SettingsPage>
        </QueryClientProvider>
      </AllI18n>,
    )
    expect(await screen.findAllByText(/· newest /)).not.toHaveLength(0)
  })

  it('shows the empty state', async () => {
    fetchMock.mockImplementation((url: string) =>
      Promise.resolve(reply(url, [])),
    )
    renderCard()
    expect(await screen.findByText(/no backups yet/i)).toBeTruthy()
  })

  it('hides the card when the list is forbidden', async () => {
    fetchMock.mockResolvedValue(json({ error: 'forbidden' }, 403))
    const { container } = renderCard()
    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalled()
    })
    await waitFor(() => {
      expect(container.textContent).toBe('')
    })
  })

  it('shows a list failure with a retry instead of hiding the card', async () => {
    fetchMock.mockResolvedValue(json({ error: 'disk unreadable' }, 500))
    renderCard()
    expect((await screen.findByRole('alert')).textContent).toContain(
      'disk unreadable',
    )
  })

  it('creates a backup with POST and refreshes the list', async () => {
    fetchMock.mockImplementation((url: string, init?: RequestInit) =>
      Promise.resolve(
        init?.method === 'POST' ? json(backup, 201) : reply(url, []),
      ),
    )
    renderCard()
    await userEvent.click(
      await screen.findByRole('button', { name: /back up now/i }),
    )
    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalledWith('/api/v1/system/backups', {
        method: 'POST',
      })
    })
    await waitFor(() => {
      const gets = fetchMock.mock.calls.filter(
        (c) => (c[1] as RequestInit | undefined)?.method === undefined,
      )
      expect(gets.length).toBeGreaterThanOrEqual(2)
    })
  })

  it('deletes a backup after confirming', async () => {
    fetchMock.mockImplementation((url: string, init?: RequestInit) =>
      Promise.resolve(
        init?.method === 'DELETE'
          ? new Response(null, { status: 204 })
          : reply(url, [backup]),
      ),
    )
    renderCard()
    await userEvent.click(
      await screen.findByRole('button', { name: /^delete$/i }),
    )
    const buttons = await screen.findAllByRole('button', { name: /^delete$/i })
    await userEvent.click(buttons.at(-1) as HTMLElement)
    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalledWith(
        `/api/v1/system/backups/${backup.name}`,
        { method: 'DELETE' },
      )
    })
  })
})
