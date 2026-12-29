import { fireEvent, render, screen } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { createTestQueryClient } from '@/test/testQueryClient'
import { LogArchiveObjects } from './LogArchiveObjects'
import { AllI18n } from '@/test/allI18n'

const object = (key: string) => ({ key, size: 10, last_modified: '' })

afterEach(() => vi.unstubAllGlobals())

describe('LogArchiveObjects', () => {
  it('loads the next page with the cursor', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) =>
        Promise.resolve(
          Response.json(
            url.includes('cursor=c1')
              ? { objects: [object('logs/api/second')] }
              : { objects: [object('logs/api/first')], next: 'c1' },
          ),
        ),
      ),
    )
    render(
      <QueryClientProvider client={createTestQueryClient()}>
        <AllI18n>
          <LogArchiveObjects appName="api" targetId="bkt" />
        </AllI18n>
      </QueryClientProvider>,
    )
    fireEvent.click(await screen.findByRole('button', { name: 'Load more' }))
    expect(await screen.findByText('logs/api/second')).toBeInTheDocument()
    expect(screen.getByText('logs/api/first')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Load more' })).toBeNull()
  })
})
