import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { PipelineCacheVolumesCard } from './PipelineCacheVolumesCard'

const abilities = vi.hoisted(() => ({ root: true }))
vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({ role: null, can: () => abilities.root }),
}))

afterEach(() => {
  vi.unstubAllGlobals()
  abilities.root = true
})

const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })

const vol = {
  name: 'lr-cache-web-main',
  pr: false,
  size_bytes: 2048,
  created_at: '2026-12-01T10:00:00Z',
  in_use: false,
}

describe('PipelineCacheVolumesCard', () => {
  it('lists volumes and prunes after confirm', async () => {
    const fetchMock = vi.fn((_url: string, init?: RequestInit) =>
      Promise.resolve(
        init?.method === 'POST'
          ? json({
              dry_run: false,
              limit_bytes: 1,
              total_bytes: 2048,
              removed: [vol],
              freed_bytes: 2048,
              over_bytes: 0,
            })
          : json({ volumes: [vol], total_bytes: 2048 }),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    renderWithQueryI18n(<PipelineCacheVolumesCard />)
    const user = userEvent.setup()
    expect(await screen.findByText('lr-cache-web-main')).toBeVisible()
    await user.click(screen.getByRole('button', { name: 'Prune to cap' }))
    const confirm = await screen.findAllByRole('button', {
      name: 'Prune to cap',
    })
    await user.click(confirm.at(-1) as HTMLElement)
    expect(await screen.findByRole('status')).toBeInTheDocument()
    expect(fetchMock).toHaveBeenCalledWith(
      '/api/v1/pipelines/cache-volumes/prune',
      expect.objectContaining({ method: 'POST' }),
    )
  })

  it('disables prune without Root', async () => {
    abilities.root = false
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(json({ volumes: [vol], total_bytes: 2048 }))),
    )
    renderWithQueryI18n(<PipelineCacheVolumesCard />)
    await screen.findByText('lr-cache-web-main')
    expect(screen.getByRole('button', { name: 'Prune to cap' })).toBeDisabled()
  })
})
