import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import type { StorageBucket } from '../../types/storageBuckets'
import { BucketCopyDialog } from './BucketCopyDialog'

afterEach(() => {
  vi.unstubAllGlobals()
})

const bucket = { id: 'b1', name: 'uploads' } as StorageBucket

describe('BucketCopyDialog', () => {
  it('shows the plan before it copies, without overwrite', async () => {
    const bodies: string[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string, init?: RequestInit) => {
        if (!url.endsWith('/copy')) {
          return Promise.resolve(
            new Response(
              JSON.stringify([bucket, { id: 'b2', name: 'archive' }]),
            ),
          )
        }
        bodies.push(init?.body as string)
        return Promise.resolve(
          new Response(
            JSON.stringify({
              plan: { missing: 2, different_size: 0, same_size: 0 },
              warnings: ['metadata_not_copied'],
              plan_hash: 'h1',
            }),
          ),
        )
      }),
    )
    renderWithQueryI18n(<BucketCopyDialog bucket={bucket} onClose={() => {}} />)
    const user = userEvent.setup()
    await user.click(screen.getByLabelText('Copy to'))
    await user.click(await screen.findByRole('option', { name: 'archive' }))
    await user.click(screen.getByRole('button', { name: 'Show plan' }))
    await user.click(await screen.findByRole('button', { name: 'Copy' }))
    expect(bodies).toEqual([
      JSON.stringify({ to: 'b2', overwrite: false, dry_run: true }),
      JSON.stringify({
        to: 'b2',
        overwrite: false,
        dry_run: false,
        plan_hash: 'h1',
      }),
    ])
  })
})
