import { fireEvent, screen, waitFor } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { ApiError } from '../lib/apiError'
import { renderWithQueryI18n } from '../test/renderWithQuery'
import { useInboxEntries } from '../queries/inboxFeed'
import { ArchiveBrowseDialog } from './ArchiveBrowseDialog'
import { IngressCloudflareSwitch } from './IngressCloudflareSwitch'
import { PoolCard } from './nodes/PoolCard'
import { EnvironmentVarsLost } from './EnvironmentVarsLost'
import { OutageReport } from './homelab/OutageReport'
import { RollbackTargetBanner } from './RollbackTargetBanner'
import { ThreatCard } from './security/ThreatCard'

const apiRequest = vi.hoisted(() => vi.fn())
vi.mock('../lib/apiRequest', () => ({ apiRequest }))

const failure = () => Promise.reject(new ApiError(500, 'boom'))
const retry = () => screen.findByRole('button', { name: /retry|try again/i })

function InboxProbe() {
  const { allFailed } = useInboxEntries()
  return <p>{allFailed ? 'all failed' : 'ok'}</p>
}

beforeEach(() => {
  apiRequest.mockReset()
  // Some queries call fetch directly.
  vi.stubGlobal('fetch', () =>
    Promise.resolve(new Response('{"error":"boom"}', { status: 500 })),
  )
})

describe('failed reads are shown', () => {
  it('server security card shows retry on a 500', async () => {
    apiRequest.mockImplementation(failure)
    renderWithQueryI18n(<ThreatCard nodeId="n1" />)
    expect(await retry()).toBeInTheDocument()
  })

  it('server security card stays hidden on a 404', async () => {
    apiRequest.mockImplementation(() =>
      Promise.reject(new ApiError(404, 'absent')),
    )
    const { container } = renderWithQueryI18n(<ThreatCard nodeId="n1" />)
    await waitFor(() => expect(apiRequest).toHaveBeenCalled())
    expect(container).toBeEmptyDOMElement()
  })

  it('inbox reports when every source failed', async () => {
    apiRequest.mockImplementation(failure)
    renderWithQueryI18n(<InboxProbe />)
    expect(await screen.findByText('all failed')).toBeInTheDocument()
  })

  it('pool card stays with retry on a 500', async () => {
    apiRequest.mockImplementation(failure)
    renderWithQueryI18n(<PoolCard nodeId="n1" />)
    expect(await retry()).toBeInTheDocument()
  })

  it('cloudflare switch shows its load error', async () => {
    apiRequest.mockImplementation(failure)
    renderWithQueryI18n(<IngressCloudflareSwitch />)
    expect(await retry()).toBeInTheDocument()
  })

  it('archive browser shows the read error', async () => {
    apiRequest.mockImplementation(failure)
    const bundle = { id: 'b1', rows: { audit: 1 } } as unknown as Parameters<
      typeof ArchiveBrowseDialog
    >[0]['bundle']
    renderWithQueryI18n(
      <ArchiveBrowseDialog bundle={bundle} onClose={() => undefined} />,
    )
    expect(await retry()).toBeInTheDocument()
  })

  it('delete environment shows the lost variables read error', async () => {
    apiRequest.mockImplementation(failure)
    renderWithQueryI18n(<EnvironmentVarsLost id="e1" />)
    expect(await retry()).toBeInTheDocument()
  })

  it('rollback banner offers retry', async () => {
    apiRequest.mockImplementation(failure)
    renderWithQueryI18n(<RollbackTargetBanner appName="web" />)
    expect(await retry()).toBeInTheDocument()
  })
})

describe('OutageReport', () => {
  it('run all restarts every app and one failure does not stop the rest', async () => {
    const posted: string[] = []
    apiRequest.mockImplementation(
      (path: string, init?: { method?: string }) => {
        if (init?.method === 'POST') {
          posted.push(path)
          return path.includes('/api/v1/apps/a/')
            ? failure()
            : Promise.resolve()
        }
        if (path === '/api/v1/outages') {
          return Promise.resolve({ outages: [{ id: 'o1' }] })
        }
        return Promise.resolve({
          id: 'o1',
          kind: 'reboot',
          started_at: '2026-01-01T00:00:00Z',
          ended_at: '2026-01-01T00:05:00Z',
          duration_seconds: 300,
          apps_not_back: ['a', 'b'],
          missed_tasks: [],
          missed_backups: [],
        })
      },
    )
    renderWithQueryI18n(<OutageReport />)
    fireEvent.click(
      await screen.findByRole('button', { name: 'Run all missed' }),
    )
    const buttons = screen.getAllByRole('button', { name: 'Run all missed' })
    fireEvent.click(buttons[buttons.length - 1] as HTMLElement)
    await waitFor(() =>
      expect(posted).toEqual([
        '/api/v1/apps/a/restart',
        '/api/v1/apps/b/restart',
      ]),
    )
  })
})
