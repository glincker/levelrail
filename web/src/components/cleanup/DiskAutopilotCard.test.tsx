import { cleanup, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '@/test/allI18n'
import { renderWithQuery } from '@/test/renderWithQuery'
import { DiskAutopilotCard } from './DiskAutopilotCard'

vi.mock('../../hooks/useIsRoot', () => ({ useIsRoot: () => true }))

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

describe('DiskAutopilotCard', () => {
  it('runs only after a preview and a confirm', async () => {
    const posts: string[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string, init?: RequestInit) => {
        if (init?.method === 'POST') posts.push(url)
        const body =
          init?.method === 'POST'
            ? {
                outcome: 'dry_run',
                planned: [{ kind: 'images', count: 2, bytes: 1024 }],
                reclaimed_bytes: 0,
              }
            : {
                settings: { enabled: true, threshold_free_percent: 15 },
                last_reclaimed_bytes: 0,
                free_percent: 40,
              }
        return Promise.resolve(new Response(JSON.stringify(body)))
      }),
    )
    renderWithQuery(
      <AllI18n>
        <DiskAutopilotCard />
      </AllI18n>,
    )
    const run = await screen.findByRole('button', { name: 'Run now' })
    expect(run).toHaveProperty('disabled', true)
    await userEvent.click(screen.getByRole('button', { name: 'Preview' }))
    await screen.findByText(/Dangling images/)
    await userEvent.click(run)
    expect(await screen.findByText('Run disk autopilot now?')).toBeTruthy()
    expect(posts).toEqual(['/api/v1/system/disk-autopilot/run?dry_run=true'])
  })

  it('offers a retry when the status cannot load', async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve(new Response('{}', { status: 500 })),
    )
    vi.stubGlobal('fetch', fetchMock)
    renderWithQuery(
      <AllI18n>
        <DiskAutopilotCard />
      </AllI18n>,
    )
    await userEvent.click(await screen.findByRole('button', { name: 'Retry' }))
    expect(fetchMock).toHaveBeenCalledTimes(2)
  })
})
