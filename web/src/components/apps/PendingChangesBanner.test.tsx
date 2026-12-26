import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '../../test/allI18n'
import { PendingChangesBanner } from './PendingChangesBanner'

const json = (body: unknown) => new Response(JSON.stringify(body))

const abilities = vi.hoisted(() => ({ write: true }))
vi.mock('../../hooks/useAbilities', () => ({
  useAbilities: () => ({ role: 'operator', can: () => abilities.write }),
}))

describe('PendingChangesBanner', () => {
  afterEach(() => {
    abilities.write = true
    vi.unstubAllGlobals()
  })

  it('disables Apply all with a reason without write', async () => {
    abilities.write = false
    vi.stubGlobal('fetch', () =>
      Promise.resolve(json({ apps: [{ name: 'web' }] })),
    )
    render(
      <AllI18n>
        <QueryClientProvider client={new QueryClient()}>
          <PendingChangesBanner canAct />
        </QueryClientProvider>
      </AllI18n>,
    )

    const button = await screen.findByRole('button', { name: /apply all/i })
    expect(button.hasAttribute('disabled')).toBe(true)
    expect(screen.getByText(/write access/i)).toBeTruthy()
  })

  it('previews apply-pending for every waiting app', async () => {
    const fetchMock = vi.fn<
      (url: string, init?: RequestInit) => Promise<Response>
    >((url) =>
      Promise.resolve(
        url === '/api/v1/pending-changes'
          ? json({ apps: [{ name: 'api' }, { name: 'web' }] })
          : json({
              action: 'apply-pending',
              dry_run: true,
              results: [],
              counts: {},
            }),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    render(
      <AllI18n>
        <QueryClientProvider client={new QueryClient()}>
          <PendingChangesBanner canAct />
        </QueryClientProvider>
      </AllI18n>,
    )

    fireEvent.click(await screen.findByRole('button', { name: /apply all/i }))

    await waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(2))
    expect(
      JSON.parse(fetchMock.mock.calls[1]?.[1]?.body as string),
    ).toMatchObject({
      action: 'apply-pending',
      names: ['api', 'web'],
      dry_run: true,
    })
  })
})
