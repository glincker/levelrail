import { afterEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen, waitFor } from '@testing-library/react'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { ConnectBucketDialog } from './ConnectBucketDialog'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: React.ReactNode }) => (
    <a href="/">{children}</a>
  ),
}))
vi.mock('@/components/ui/toast', () => ({ toast: { add: vi.fn() } }))

afterEach(() => vi.unstubAllGlobals())

function stubFetch() {
  const fetchMock = vi.fn((_url: string, init?: RequestInit) => {
    const body =
      init?.method === 'POST'
        ? { id: 'ab_1' }
        : [{ id: 'd1', name: 'main', kind: 's3', bucket: 'files' }]
    return Promise.resolve(
      new Response(JSON.stringify(body), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      }),
    )
  })
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

async function openDialog() {
  renderWithQueryI18n(<ConnectBucketDialog />)
  fireEvent.click(screen.getByRole('button', { name: /Connect bucket/ }))
  await screen.findByRole('radio', { name: /Private/ })
}

function posted(fetchMock: ReturnType<typeof stubFetch>) {
  const calls = fetchMock.mock.calls as unknown as [string, RequestInit][]
  const post = calls.find((c) => c[1]?.method === 'POST')
  return JSON.parse(post?.[1]?.body as string) as Record<string, unknown>
}

describe('ConnectBucketDialog presets', () => {
  it('preselects private and submits without opening Customize', async () => {
    const fetchMock = stubFetch()
    await openDialog()
    expect(screen.getByRole('radio', { name: /Private/ })).toBeChecked()
    expect(screen.getByRole('button', { name: 'Customize' })).toHaveAttribute(
      'aria-expanded',
      'false',
    )
    fireEvent.change(screen.getByLabelText('Name'), {
      target: { value: 'media-files' },
    })
    fireEvent.click(screen.getByRole('button', { name: 'Connect' }))
    await waitFor(() => expect(fetchMock.mock.calls.length).toBeGreaterThan(1))
    expect(posted(fetchMock)).toMatchObject({
      name: 'media-files',
      visibility: 'private',
      serving_mode: 'direct',
    })
  })

  it('switching to the CDN preset changes the payload and prefills Customize', async () => {
    const fetchMock = stubFetch()
    await openDialog()
    fireEvent.click(screen.getByRole('radio', { name: /Behind a CDN/ }))
    fireEvent.change(screen.getByLabelText('Name'), {
      target: { value: 'media-files' },
    })
    fireEvent.change(screen.getByLabelText('CDN base URL'), {
      target: { value: 'https://cdn.example.com' },
    })
    fireEvent.click(screen.getByRole('button', { name: 'Customize' }))
    expect(screen.getByLabelText('Serving')).toHaveTextContent(/CDN/)
    fireEvent.click(screen.getByRole('button', { name: 'Connect' }))
    await waitFor(() => expect(fetchMock.mock.calls.length).toBeGreaterThan(1))
    expect(posted(fetchMock)).toMatchObject({
      serving_mode: 'cdn',
      cdn_base_url: 'https://cdn.example.com',
    })
  })
})
