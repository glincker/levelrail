import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { EnvironmentEnvCopyDialog } from './EnvironmentEnvCopyDialog'

const offerRestart = vi.hoisted(() => vi.fn())
vi.mock('./env/useSharedEnvRestartOffers', () => ({
  useSharedEnvRestartOffers: () => ({
    offerRestart,
    offers: <p>restart-panel</p>,
  }),
}))

describe('EnvironmentEnvCopyDialog restart offer', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('reads usage before the copy and offers the changed keys', async () => {
    const order: string[] = []
    const usage = [{ key: 'A', apps: ['web'], hidden_apps: 0 }]
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string, init?: RequestInit) => {
        const body = typeof init?.body === 'string' ? init.body : ''
        const real = body.includes('"dry_run":false')
        if (url.endsWith('/env/usage')) order.push('usage')
        else if (real) order.push('copy')
        return Promise.resolve(
          new Response(
            JSON.stringify(
              url.endsWith('/env/usage')
                ? usage
                : {
                    results: [
                      { key: 'A', action: 'overwrite', secret: false },
                      { key: 'B', action: 'skip', secret: false },
                      { key: 'C', action: 'declared', secret: true },
                    ],
                  },
            ),
          ),
        )
      }),
    )
    render(
      <QueryClientProvider client={new QueryClient()}>
        <EnvironmentEnvCopyDialog
          open
          onOpenChange={vi.fn()}
          projectId="proj_1"
          compareA="env_a"
          compareB="env_b"
          from="env_a"
          to="env_b"
          fromName="staging"
          toName="production"
          keys={['A', 'B', 'C']}
        />
      </QueryClientProvider>,
    )

    await userEvent.click(
      await screen.findByRole('button', { name: 'compare.copyDialog.apply' }),
    )

    expect(await screen.findByText('restart-panel')).toBeTruthy()
    expect(order).toEqual(['usage', 'copy'])
    expect(offerRestart).toHaveBeenCalledWith(
      { changed: ['A'], removed: [] },
      usage,
    )
  })
})
