import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { BucketFileList } from './BucketFileList'

vi.mock('@tanstack/react-virtual', () => ({
  useVirtualizer: ({ count }: { count: number }) => ({
    getTotalSize: () => count * 40,
    getVirtualItems: () =>
      Array.from({ length: count }, (_, index) => ({
        index,
        key: index,
        size: 40,
        start: index * 40,
      })),
  }),
}))

afterEach(() => {
  vi.unstubAllGlobals()
})

const file = (key: string) => ({
  key,
  size: 1,
  last_modified: '2026-12-01T00:00:00Z',
})

describe('BucketFileList', () => {
  it('deletes every selected file after one confirm', async () => {
    const fetchMock = vi.fn<
      (url: string, init?: RequestInit) => Promise<Response>
    >(() => Promise.resolve(new Response(null, { status: 204 })))
    vi.stubGlobal('fetch', fetchMock)
    renderWithQueryI18n(
      <BucketFileList
        bucketId="b1"
        objects={[file('a.txt'), file('dir/b.txt')]}
        hasMore={false}
        loadingMore={false}
        onLoadMore={() => {}}
      />,
    )
    const user = userEvent.setup()
    await user.click(
      screen.getByRole('checkbox', { name: 'Select all listed files' }),
    )
    await user.click(
      screen.getByRole('button', { name: 'Delete selected (2)' }),
    )
    await user.click(screen.getByRole('button', { name: 'Delete' }))
    await waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(2))
    expect(fetchMock.mock.calls.map((c) => c[0])).toEqual([
      '/api/v1/storage/buckets/b1/objects?key=a.txt',
      '/api/v1/storage/buckets/b1/objects?key=dir%2Fb.txt',
    ])
  })
})
