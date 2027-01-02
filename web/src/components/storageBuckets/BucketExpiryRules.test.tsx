import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import type { StorageBucket } from '../../types/storageBuckets'
import { BucketExpiryRules } from './BucketExpiryRules'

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
  quota_bytes: 0,
  lifecycle_days: 0,
  created_at: '2026-12-25T00:00:00Z',
  apps: [],
}

const rule = { id: 'r1', prefix: 'tmp/', expire_after_days: 3, enabled: true }

describe('BucketExpiryRules', () => {
  it('names both the day limit and the prefix rules before a run', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) =>
        Promise.resolve(
          new Response(
            JSON.stringify(
              url.endsWith('/lifecycle')
                ? { rules: [rule], max_rules: 10 }
                : { objects: [] },
            ),
          ),
        ),
      ),
    )
    renderWithQueryI18n(
      <BucketExpiryRules bucket={{ ...bucket, lifecycle_days: 7 }} />,
    )
    const user = userEvent.setup()
    await screen.findByDisplayValue('tmp/')
    await user.click(screen.getByRole('button', { name: 'Preview' }))
    const run = screen.getByRole('button', { name: 'Run expiry now' })
    await waitFor(() => {
      expect(run).toBeEnabled()
    })
    await user.click(run)
    expect(
      await screen.findByText(
        'Files older than 7 days and files matched by the saved expiry rules are deleted for good.',
      ),
    ).toBeInTheDocument()
  })

  it('shows why a rule stopped working', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          new Response(
            JSON.stringify({
              rules: [{ ...rule, last_error: 'access denied' }],
              max_rules: 10,
            }),
          ),
        ),
      ),
    )
    renderWithQueryI18n(<BucketExpiryRules bucket={bucket} />)
    expect(
      await screen.findByText('Last run failed: access denied'),
    ).toBeInTheDocument()
  })

  it('offers a retry after a load error', async () => {
    const fetchMock = vi
      .fn()
      .mockResolvedValueOnce(
        new Response(JSON.stringify({ error: 'boom' }), { status: 500 }),
      )
      .mockImplementation(() =>
        Promise.resolve(
          new Response(JSON.stringify({ rules: [rule], max_rules: 10 })),
        ),
      )
    vi.stubGlobal('fetch', fetchMock)
    renderWithQueryI18n(<BucketExpiryRules bucket={bucket} />)
    const user = userEvent.setup()
    await user.click(await screen.findByRole('button', { name: 'Try again' }))
    expect(await screen.findByDisplayValue('tmp/')).toBeInTheDocument()
  })

  it('runs saved prefix rules after a preview, not while drafts are unsaved', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) =>
        Promise.resolve(
          new Response(
            JSON.stringify(
              url.endsWith('/lifecycle')
                ? { rules: [rule], max_rules: 10 }
                : { objects: [] },
            ),
          ),
        ),
      ),
    )
    renderWithQueryI18n(<BucketExpiryRules bucket={bucket} />)
    const user = userEvent.setup()
    const run = await screen.findByRole('button', { name: 'Run expiry now' })
    expect(run).toBeDisabled()
    await user.click(screen.getByRole('button', { name: 'Preview' }))
    await waitFor(() => {
      expect(run).toBeEnabled()
    })
    await user.type(screen.getByLabelText('Days'), '0')
    await user.click(screen.getByRole('button', { name: 'Preview' }))
    expect(
      await screen.findByText('Nothing would be deleted now.'),
    ).toBeInTheDocument()
    expect(run).toBeDisabled()
  })
})
