import { fireEvent, render, screen } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '@/test/allI18n'
import { createTestQueryClient } from '@/test/testQueryClient'
import type { BadReleaseReport, JudgedRelease } from '../../types/badRelease'
import { BadReleaseCard } from './BadReleaseCard'

vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({ role: 'admin', can: () => true }),
}))

afterEach(() => {
  vi.unstubAllGlobals()
})

function release(
  id: string,
  verdict: JudgedRelease['verdict'],
  why: string,
): JudgedRelease {
  return {
    deploy_id: id,
    image: `web:${id}`,
    from: '2026-12-01T10:00:00Z',
    to: '2026-12-02T10:00:00Z',
    live: false,
    window_seconds: 86400,
    signals: {
      restarts: null,
      new_error_groups: null,
      traffic: null,
      crash_loop: false,
      oom_killed: false,
      failed_deploys: 0,
    },
    verdict,
    why: [why],
  }
}

const found: BadReleaseReport = {
  app: 'web',
  status: 'found',
  summary: 's',
  first_bad_deploy_id: 'v2',
  rollback_candidate: { deploy_id: 'v1', image: 'web:v1' },
  releases: [
    release('v1', 'good', 'starting point'),
    release('v2', 'worse', 'more restarts'),
  ],
  notes: ['correlation only'],
}

function stubApi(report: BadReleaseReport) {
  const fetchMock = vi.fn((url: string, init?: RequestInit) =>
    Promise.resolve(
      new Response(
        JSON.stringify(
          init?.method
            ? {}
            : url.endsWith('/bad-release')
              ? report
              : { name: 'web' },
        ),
      ),
    ),
  )
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

function renderCard() {
  render(
    <QueryClientProvider client={createTestQueryClient()}>
      <AllI18n>
        <BadReleaseCard name="web" />
      </AllI18n>
    </QueryClientProvider>,
  )
  fireEvent.click(screen.getByRole('button', { name: 'Compare releases' }))
}

describe('BadReleaseCard', () => {
  it('marks the first bad release and shows reasons on select', async () => {
    stubApi(found)
    renderCard()
    expect(await screen.findByText('First bad')).toBeInTheDocument()
    expect(screen.getByText('more restarts')).toBeInTheDocument()
    expect(screen.getAllByText('no data').length).toBeGreaterThan(0)
    fireEvent.click(screen.getByRole('button', { name: /^web:v1/ }))
    expect(screen.getByText('starting point')).toBeInTheDocument()
  })

  it('rolls back through the deploy rollback endpoint after confirming', async () => {
    const fetchMock = stubApi(found)
    renderCard()
    fireEvent.click(
      await screen.findByRole('button', { name: 'Roll back to web:v1' }),
    )
    const confirm = await screen.findByRole('button', { name: 'Roll back' })
    await vi.waitFor(() => {
      expect(confirm).toBeEnabled()
    })
    fireEvent.click(confirm)
    await vi.waitFor(() => {
      expect(fetchMock).toHaveBeenCalledWith(
        '/api/v1/apps/web/deploys/v1/rollback',
        expect.objectContaining({ method: 'POST' }),
      )
    })
  })

  it('says there is not enough data and offers no rollback', async () => {
    stubApi({
      app: 'web',
      status: 'not_enough_data',
      summary: 's',
      releases: [release('v1', 'not_enough_data', 'too short')],
      notes: [],
    })
    renderCard()
    expect(
      await screen.findByText('Not enough data to tell'),
    ).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /Roll back/ })).toBeNull()
  })
})
