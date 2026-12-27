import { cleanup, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '@/test/allI18n'
import { renderWithQuery } from '@/test/renderWithQuery'
import { DockerNetworksCard } from './DockerNetworksCard'

vi.mock('../../hooks/useIsRoot', () => ({ useIsRoot: () => true }))

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

describe('DockerNetworksCard', () => {
  it('lists the dry run candidates before removing anything', async () => {
    const sent: unknown[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((_url: string, init?: RequestInit) => {
        if (init?.method === 'POST') sent.push(init.body)
        const body =
          init?.method === 'POST'
            ? { dry_run: true, candidates: ['lr-old'], removed: [] }
            : { pool: { enabled: false }, networks: [], orphan_count: 1 }
        return Promise.resolve(new Response(JSON.stringify(body)))
      }),
    )
    renderWithQuery(
      <AllI18n>
        <DockerNetworksCard />
      </AllI18n>,
    )
    await userEvent.click(
      await screen.findByRole('button', { name: 'Remove unused' }),
    )
    expect(await screen.findByText('lr-old')).toBeTruthy()
    expect(sent).toEqual(['{"dry_run":true}'])
  })

  it('retries after a load error', async () => {
    const fetchSpy = vi
      .fn()
      .mockResolvedValueOnce(new Response('{}', { status: 503 }))
      .mockResolvedValue(
        new Response(
          JSON.stringify({ pool: { enabled: false }, networks: [] }),
        ),
      )
    vi.stubGlobal('fetch', fetchSpy)
    renderWithQuery(
      <AllI18n>
        <DockerNetworksCard />
      </AllI18n>,
    )
    await userEvent.click(await screen.findByRole('button', { name: 'Retry' }))
    expect(await screen.findByText('No networks found.')).toBeTruthy()
  })
})
