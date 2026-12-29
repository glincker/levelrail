import { QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '@/test/allI18n'
import { createTestQueryClient } from '@/test/testQueryClient'
import backupsEn from '@/locales/en/backups.json'
import { ExternalDbBackups } from './ExternalDbBackups'

vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({ can: () => false }),
}))
vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: React.ReactNode }) => <a>{children}</a>,
}))

describe('ExternalDbBackups', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('adds a next step to a failed run with a storage error', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) =>
        Promise.resolve(
          new Response(
            JSON.stringify(
              url.includes('backup-targets')
                ? []
                : {
                    runs: [
                      {
                        id: 'r1',
                        target_id: 't1',
                        status: 'failed',
                        started_at: '2026-01-01T00:00:00Z',
                        error: 'api error NoSuchBucket: gone',
                      },
                    ],
                  },
            ),
            { headers: { 'Content-Type': 'application/json' } },
          ),
        ),
      ),
    )
    render(
      <AllI18n>
        <QueryClientProvider client={createTestQueryClient()}>
          <ExternalDbBackups name="shop" />
        </QueryClientProvider>
      </AllI18n>,
    )
    expect(
      await screen.findByText(backupsEn.errorHint.bucket, { exact: false }),
    ).toBeInTheDocument()
  })
})
