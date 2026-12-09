import { fireEvent, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { hubRunControls } from '../../lib/hubView'
import type { HubRun } from '../../queries/hub'
import { HubRunActions } from './HubRunActions'
import { RunnerCard } from './HubRunnersView'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: React.ReactNode }) => (
    <a href="/x">{children}</a>
  ),
}))

const run: HubRun = {
  kind: 'deploy',
  id: 'dep_1',
  app: 'shop',
  status: 'failed',
  duration_ms: 1000,
  stages: null,
}

const json = (body: unknown) =>
  new Response(JSON.stringify(body), {
    status: 200,
    headers: { 'Content-Type': 'application/json' },
  })

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('hub run actions', () => {
  it('allows only what the status allows', () => {
    expect(hubRunControls('building')).toEqual({ cancel: true, retry: false })
    expect(hubRunControls('failed')).toEqual({ cancel: false, retry: true })
    expect(hubRunControls('ready')).toEqual({ cancel: false, retry: false })
  })

  it('retries a failed deploy with the image of that attempt', async () => {
    const fetchMock = vi
      .fn()
      .mockResolvedValueOnce(json([{ id: 'dep_1', image: 'shop:abc' }]))
      .mockResolvedValue(json({}))
    vi.stubGlobal('fetch', fetchMock)
    renderWithQueryI18n(<HubRunActions run={run} />)
    expect(screen.getByRole('link', { name: /Logs/ })).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: /Retry/ }))
    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalledTimes(2)
    })
    const [url, init] = fetchMock.mock.calls[1] as [string, RequestInit]
    expect(url).toBe('/api/v1/apps/shop/deploys')
    expect(JSON.parse(init.body as string)).toMatchObject({
      image: 'shop:abc',
      rerun_of: 'dep_1',
    })
  })

  it('confirms before canceling a pipeline run', async () => {
    const fetchMock = vi.fn().mockResolvedValue(json({}))
    vi.stubGlobal('fetch', fetchMock)
    renderWithQueryI18n(
      <HubRunActions run={{ ...run, kind: 'pipeline', status: 'running' }} />,
    )
    fireEvent.click(screen.getByRole('button', { name: /Cancel/ }))
    expect(fetchMock).not.toHaveBeenCalled()
    fireEvent.click(await screen.findByRole('button', { name: 'Cancel it' }))
    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalledWith(
        '/api/v1/apps/shop/pipeline-runs/dep_1/cancel',
        expect.objectContaining({ method: 'POST' }),
      )
    })
  })

  it('lists the work running on a runner with a way into its logs', () => {
    renderWithQueryI18n(
      <ul>
        <RunnerCard
          runner={{
            id: 'n1',
            name: 'edge',
            kind: 'node',
            status: 'busy',
            pressure: 'low',
            slots_used: 1,
            slots_total: 2,
            builds_waiting: 0,
            pipeline_jobs: 0,
          }}
          work={[
            {
              id: 'dep_1',
              kind: 'build',
              state: 'running',
              app: 'shop',
              deploy_id: 'dep_1',
              since: '2026-01-01T00:00:00Z',
              age_seconds: 5,
              can_cancel: false,
              runner: 'edge',
            },
          ]}
        />
      </ul>,
    )
    expect(
      screen.getByRole('list', { name: 'Running on edge' }),
    ).toHaveTextContent('shop')
    expect(screen.getByRole('link', { name: /Logs/ })).toBeInTheDocument()
  })
})
