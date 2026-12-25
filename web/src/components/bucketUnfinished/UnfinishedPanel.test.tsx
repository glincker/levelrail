import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import '../../i18n'
import { UnfinishedPanel } from './UnfinishedPanel'

function renderPanel(body: object) {
  vi.stubGlobal(
    'fetch',
    vi.fn(() => Promise.resolve(Response.json(body))),
  )
  render(
    <QueryClientProvider client={new QueryClient()}>
      <UnfinishedPanel bucketId="bkt_1" />
    </QueryClientProvider>,
  )
}

describe('UnfinishedPanel', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('says not supported instead of nothing found', async () => {
    renderPanel({
      supported: false,
      uploads: [],
      bytes: 0,
      truncated: false,
      min_age_seconds: 604800,
    })
    expect(await screen.findByText(/not supported here/i)).toBeInTheDocument()
    expect(screen.queryByRole('button')).not.toBeInTheDocument()
  })

  it('does not present an empty list as proof', async () => {
    renderPanel({
      supported: true,
      uploads: [],
      bytes: 0,
      truncated: false,
      min_age_seconds: 604800,
    })
    expect(
      await screen.findByText(/does not prove there are none/i),
    ).toBeInTheDocument()
  })

  it('offers no removal while every upload is too young', async () => {
    renderPanel({
      supported: true,
      uploads: [
        {
          key: 'big.bin',
          upload_id: 'u1',
          started: new Date().toISOString(),
          bytes: 10,
          last_activity: new Date().toISOString(),
          size_known: true,
          old_enough: false,
        },
      ],
      bytes: 10,
      truncated: false,
      min_age_seconds: 604800,
    })
    expect(await screen.findByText(/never finished/i)).toBeInTheDocument()
    expect(screen.queryByRole('button')).not.toBeInTheDocument()
  })
})
