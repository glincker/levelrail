import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import OutsideImagesCard from './OutsideImagesCard'

vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({ role: null, can: () => true }),
}))

afterEach(() => {
  vi.unstubAllGlobals()
})

const json = (body: unknown) =>
  new Response(JSON.stringify(body), {
    headers: { 'Content-Type': 'application/json' },
  })

const report = {
  total: 2,
  gone: 1,
  gone_without_copy: 1,
  skipped: 0,
  images: [
    { app: 'web', image: 'acme/web:1', source: 'docker.io', state: 'gone' },
    {
      app: 'api',
      image: 'acme/api:1',
      source: 'docker.io',
      state: 'available',
    },
  ],
}

describe('OutsideImagesCard', () => {
  it('says why the outside images could not be checked', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) =>
        Promise.resolve(
          url.endsWith('/upstream')
            ? new Response(JSON.stringify({ error: 'store is locked' }), {
                status: 500,
              })
            : json({ images: [] }),
        ),
      ),
    )
    renderWithQueryI18n(<OutsideImagesCard />)
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'store is locked',
    )
    expect(screen.getByRole('button', { name: 'Retry' })).toBeInTheDocument()
  })

  it('reports the gone image and plans a copy of only that app', async () => {
    const fetchMock = vi.fn((url: string, init?: RequestInit) => {
      if (init?.method === 'POST') {
        return Promise.resolve(
          json({
            plan_hash: 'h',
            registry: 'reg.example.com',
            total_bytes: 0,
            items: [{ app: 'web', size_known: false, status: 'blocked' }],
          }),
        )
      }
      if (url.endsWith('/upstream')) return Promise.resolve(json(report))
      if (url.includes('registry-credentials')) {
        return Promise.resolve(json([]))
      }
      return Promise.resolve(json({ images: [] }))
    })
    vi.stubGlobal('fetch', fetchMock)
    renderWithQueryI18n(<OutsideImagesCard />)
    expect(
      await screen.findByText(/1 of your 2 images are gone/),
    ).toBeInTheDocument()

    const user = userEvent.setup()
    await user.click(screen.getByRole('button', { name: 'Keep a copy' }))
    expect(
      await screen.findByText('Blocked · size unknown'),
    ).toBeInTheDocument()
    const post = fetchMock.mock.calls.find((c) => c[1]?.method === 'POST')
    expect(post?.[1]?.body).toBe(
      JSON.stringify({ apps: ['web'], dry_run: true }),
    )
  })

  it('starts a copy and shows how the job ended', async () => {
    const plan = (status: string, extra: object) => ({
      plan_hash: 'h',
      registry: 'reg.example.com',
      total_bytes: 0,
      kept: 0,
      failed: 0,
      items: [{ app: 'web', size_known: false, status }],
      ...extra,
    })
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string, init?: RequestInit) => {
        if (init?.method === 'POST') {
          const dry = (init.body as string).includes('dry_run')
          return Promise.resolve(
            json(plan('ready', dry ? {} : { state: 'running' })),
          )
        }
        if (url.endsWith('/keep/job')) {
          return Promise.resolve(json(plan('kept', { state: 'done', kept: 1 })))
        }
        if (url.endsWith('/upstream')) return Promise.resolve(json(report))
        if (url.includes('registry-credentials')) {
          return Promise.resolve(json([]))
        }
        return Promise.resolve(json({ images: [] }))
      }),
    )
    renderWithQueryI18n(<OutsideImagesCard />)
    const user = userEvent.setup()
    await user.click(await screen.findByRole('button', { name: 'Keep a copy' }))
    await screen.findByText('Ready · size unknown')
    await user.click(
      within(screen.getByRole('dialog')).getByRole('button', {
        name: 'Keep a copy',
      }),
    )
    expect(await screen.findByText('1 kept, 0 failed.')).toBeInTheDocument()
  })
})
