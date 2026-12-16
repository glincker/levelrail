import { afterEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen, waitFor } from '@testing-library/react'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { CreateBucketDialog } from './CreateBucketDialog'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: React.ReactNode }) => (
    <a href="/">{children}</a>
  ),
}))
vi.mock('@/components/ui/toast', () => ({ toast: { add: vi.fn() } }))

afterEach(() => vi.unstubAllGlobals())

function stubFetch() {
  const fetchMock = vi.fn((url: string, init?: RequestInit) => {
    const body =
      init?.method === 'POST'
        ? { id: 'b_1' }
        : String(url).includes('destinations')
          ? [{ id: 'd1', name: 'main', kind: 's3', bucket: 'files' }]
          : {}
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
  renderWithQueryI18n(
    <CreateBucketDialog
      appName="web"
      open
      onOpenChange={() => undefined}
      onCreated={() => undefined}
    />,
  )
  await screen.findByRole('radio', { name: /Private/ })
}

function posted(fetchMock: ReturnType<typeof stubFetch>) {
  const calls = fetchMock.mock.calls as unknown as [string, RequestInit][]
  const post = calls.find((c) => c[1]?.method === 'POST')
  return JSON.parse(post?.[1]?.body as string) as Record<string, unknown>
}

describe('CreateBucketDialog presets', () => {
  it('preselects private and creates with the old defaults', async () => {
    const fetchMock = stubFetch()
    await openDialog()
    expect(screen.getByRole('radio', { name: /Private/ })).toBeChecked()
    await waitFor(() =>
      expect(
        screen.getByRole('button', { name: 'Create bucket' }),
      ).toBeEnabled(),
    )
    fireEvent.click(screen.getByRole('button', { name: 'Create bucket' }))
    await waitFor(() => expect(posted(fetchMock)).toBeTruthy())
    expect(posted(fetchMock)).toMatchObject({
      public: false,
      quota_bytes: 0,
      lifecycle_days: 0,
    })
  })

  it('the temporary preset sets expiry and shows it in Customize', async () => {
    const fetchMock = stubFetch()
    await openDialog()
    fireEvent.click(screen.getByRole('radio', { name: /Temporary/ }))
    fireEvent.click(screen.getByRole('button', { name: 'Customize' }))
    expect(screen.getByLabelText(/Delete files after/)).toHaveValue('30')
    await waitFor(() =>
      expect(
        screen.getByRole('button', { name: 'Create bucket' }),
      ).toBeEnabled(),
    )
    fireEvent.click(screen.getByRole('button', { name: 'Create bucket' }))
    await waitFor(() => expect(posted(fetchMock)).toBeTruthy())
    expect(posted(fetchMock)).toMatchObject({ lifecycle_days: 30 })
  })
})
