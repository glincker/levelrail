import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { GitSkippedDeploy } from './GitSkippedDeploy'
import { AllI18n } from '../test/allI18n'
import { createTestQueryClient } from '@/test/testQueryClient'

vi.mock('@tanstack/react-router', () => ({
  Link: () => <a href="/">deploys</a>,
  useRouter: () => undefined,
}))
vi.mock('../hooks/useCanDeploy', () => ({ useCanDeploy: () => true }))

describe('GitSkippedDeploy', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('builds the skipped commit only after a confirm', async () => {
    const builds: unknown[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
        const isBuild = (input as string).endsWith('/builds')
        if (isBuild) builds.push(JSON.parse(init?.body as string))
        return Promise.resolve({
          ok: true,
          status: 200,
          json: () =>
            Promise.resolve(
              isBuild
                ? { id: 'd1' }
                : {
                    repo_url: 'https://github.com/o/r',
                    branch: 'main',
                    build_type: 'dockerfile',
                  },
            ),
        } as unknown as Response)
      }),
    )
    render(
      <AllI18n>
        <QueryClientProvider client={createTestQueryClient()}>
          <GitSkippedDeploy appName="web" sha="abcdef1234567890" />
        </QueryClientProvider>
      </AllI18n>,
    )
    await userEvent.click(
      await screen.findByRole('button', { name: 'Deploy commit abcdef12' }),
    )
    expect(builds).toHaveLength(0)
    await userEvent.click(screen.getByRole('button', { name: 'Deploy anyway' }))
    await waitFor(() => {
      expect(builds).toEqual([
        expect.objectContaining({ ref: 'abcdef1234567890' }),
      ])
    })
  })
})
