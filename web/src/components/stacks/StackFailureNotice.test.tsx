import { afterEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen, within } from '@testing-library/react'
import { StackDetail } from './StackDetail'
import {
  jsonResponse,
  renderWithProviders,
  revision,
  stack,
} from './stacksTestUtils'
import type { Stack } from '../../types/stacks'

afterEach(() => {
  vi.unstubAllGlobals()
})

function mockApi(s: Stack, result: unknown, history = [revision(3)]) {
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string) => {
      if (url.includes('/revisions/')) {
        return Promise.resolve(
          jsonResponse({ ...revision(3, { status: 'failed' }), result }),
        )
      }
      if (url.includes('/revisions')) {
        return Promise.resolve(
          jsonResponse({ stack: s.name, revisions: history }),
        )
      }
      return Promise.resolve(jsonResponse(s))
    }),
  )
}

function renderDetail(onSelect = vi.fn()) {
  renderWithProviders(
    <StackDetail
      name="shop"
      isRoot={false}
      selection={{ diff: false, against: 'live' }}
      onSelect={onSelect}
      onBack={vi.fn()}
    />,
  )
  return onSelect
}

describe('stack failure reasons', () => {
  it('names the failed resource and opens the revision', async () => {
    mockApi(stack({ latest_status: 'failed' }), {
      error: 'lease lost',
      result: {
        results: [
          { kind: 'App', name: 'api', status: 'failed', error: 'no image' },
        ],
      },
    })
    const onSelect = renderDetail()
    expect(await screen.findByText(/no image/)).toBeInTheDocument()
    expect(screen.getByText('lease lost')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'View details' }))
    expect(onSelect).toHaveBeenCalledWith({ rev: 3, diff: false })
  })

  it('says who rejected a revision and why', async () => {
    mockApi(stack({ latest_status: 'failed' }), {
      error: 'rejected',
      rejected_by: 'grace',
      reason: 'wrong port',
    })
    renderDetail()
    expect(
      await screen.findByText('Rejected by grace: wrong port'),
    ).toBeInTheDocument()
  })

  it('offers a rollback to the newest applied revision below', async () => {
    mockApi(stack({ latest_status: 'failed' }), { error: 'lease lost' }, [
      revision(3, { status: 'failed' }),
      revision(2, { status: 'failed' }),
      revision(1),
    ])
    renderDetail()
    const notice = await screen.findByRole('region', {
      name: 'Why revision 3 did not apply',
    })
    expect(
      await within(notice).findByRole('button', {
        name: 'Roll back to revision 1',
      }),
    ).toBeInTheDocument()
  })

  it('compares a drifted stack with live in one click', async () => {
    mockApi(
      stack({ drift: { status: 'drifted', revision: 2, summary: [] } }),
      undefined,
    )
    const onSelect = renderDetail()
    fireEvent.click(
      await screen.findByRole('button', { name: 'Compare with live' }),
    )
    expect(onSelect).toHaveBeenCalledWith({
      rev: 2,
      diff: true,
      against: 'live',
    })
  })
})
