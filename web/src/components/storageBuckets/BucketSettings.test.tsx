import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import type { StorageBucket } from '../../types/storageBuckets'
import { BucketSettings } from './BucketSettings'

vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({ role: null, can: () => true }),
}))

afterEach(() => {
  vi.unstubAllGlobals()
})

const bucket: StorageBucket = {
  id: 'b1',
  name: 'media',
  target_id: 't1',
  prefix: '',
  public: false,
  quota_bytes: 500000,
  lifecycle_days: 0,
  created_at: '2026-12-25T00:00:00Z',
  apps: [],
}

describe('BucketSettings', () => {
  it('keeps a quota that is not a whole number of MB when untouched', async () => {
    const fetchMock = vi.fn<
      (url: string, init?: RequestInit) => Promise<Response>
    >(() => Promise.resolve(new Response(JSON.stringify(bucket))))
    vi.stubGlobal('fetch', fetchMock)
    renderWithQueryI18n(<BucketSettings bucket={bucket} />)
    const user = userEvent.setup()
    await user.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => {
      const put = fetchMock.mock.calls.find(([, init]) => init?.body)
      expect(JSON.parse(put?.[1]?.body as string)).toMatchObject({
        quota_bytes: 500000,
      })
    })
  })
})
