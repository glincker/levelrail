import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { RolloutPolicyCard } from './RolloutPolicyCard'

function json(body: unknown, status = 200): Response {
  return {
    ok: status < 300,
    status,
    json: () => Promise.resolve(body),
  } as unknown as Response
}

afterEach(() => vi.unstubAllGlobals())

describe('RolloutPolicyCard', () => {
  it('prefills the saved policy and PUTs edits', async () => {
    const fetchMock = vi.fn((_url: string, init?: RequestInit) =>
      Promise.resolve(
        init?.method === 'PUT'
          ? json({ max_surge: '2' })
          : json({
              app: 'web',
              strategy: 'rolling',
              replicas: 3,
              policy: { max_surge: '1' },
              progress: null,
            }),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    render(
      <QueryClientProvider client={new QueryClient()}>
        <RolloutPolicyCard appName="web" />
      </QueryClientProvider>,
    )
    const surge = await waitFor(() => {
      const el = document.getElementById('rollout-max_surge')
      if (!el) throw new Error('not rendered')
      return el
    })
    expect(surge).toHaveValue('1')
    await userEvent.clear(surge)
    await userEvent.type(surge, '2')
    await userEvent.click(screen.getByRole('button', { name: /save/i }))
    await waitFor(() =>
      expect(fetchMock).toHaveBeenCalledWith(
        '/api/v1/apps/web/rollout',
        expect.objectContaining({ method: 'PUT' }),
      ),
    )
  })
  it('keeps the timing fields when saving another field', async () => {
    const fetchMock = vi.fn((_url: string, init?: RequestInit) =>
      Promise.resolve(
        init?.method === 'PUT'
          ? json({})
          : json({
              app: 'web',
              strategy: 'rolling',
              replicas: 3,
              policy: {
                max_surge: '1',
                progress_deadline: '10m',
                min_ready: '30s',
                drain_delay: '5s',
              },
              progress: null,
            }),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    render(
      <QueryClientProvider client={new QueryClient()}>
        <RolloutPolicyCard appName="web" />
      </QueryClientProvider>,
    )
    const surge = await waitFor(() => {
      const el = document.getElementById('rollout-max_surge')
      if (!el) throw new Error('not rendered')
      return el
    })
    await userEvent.clear(surge)
    await userEvent.type(surge, '2')
    await userEvent.click(screen.getByRole('button', { name: /save/i }))
    await waitFor(() => {
      const put = fetchMock.mock.calls.find(([, i]) => i?.method === 'PUT')
      expect(JSON.parse(put?.[1]?.body as string)).toEqual({
        max_surge: '2',
        progress_deadline: '10m',
        min_ready: '30s',
        drain_delay: '5s',
      })
    })
  })
  it('does not carry one app draft into another app', async () => {
    const fetchMock = vi.fn((url: string) =>
      Promise.resolve(
        json({
          app: url.includes('/web/') ? 'web' : 'api',
          strategy: 'rolling',
          replicas: 1,
          policy: { max_surge: url.includes('/web/') ? '1' : '5' },
          progress: null,
        }),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    const client = new QueryClient()
    const ui = (name: string) => (
      <QueryClientProvider client={client}>
        <RolloutPolicyCard appName={name} />
      </QueryClientProvider>
    )
    const { rerender } = render(ui('web'))
    const field = () => document.getElementById('rollout-max_surge')
    await waitFor(() => expect(field()).toHaveValue('1'))
    await userEvent.type(field() as HTMLElement, '9')
    rerender(ui('api'))
    await waitFor(() => expect(field()).toHaveValue('5'))
  })
  function setup(policy: Record<string, string>) {
    const fetchMock = vi.fn((_url: string, init?: RequestInit) =>
      Promise.resolve(
        init?.method === 'PUT'
          ? json({})
          : json({
              app: 'web',
              strategy: 'rolling',
              replicas: 4,
              policy,
              progress: null,
            }),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    render(
      <QueryClientProvider client={new QueryClient()}>
        <RolloutPolicyCard appName="web" />
      </QueryClientProvider>,
    )
    return fetchMock
  }

  it('saves the values of a picked preset', async () => {
    const fetchMock = setup({ max_surge: '1' })
    await userEvent.click(
      await screen.findByRole('radio', { name: /presets.zeroDowntime.name/ }),
    )
    await userEvent.click(
      screen.getByRole('button', { name: /rolloutPolicy.save/ }),
    )
    await waitFor(() => {
      const put = fetchMock.mock.calls.find(([, i]) => i?.method === 'PUT')
      expect(JSON.parse(put?.[1]?.body as string)).toMatchObject({
        max_surge: '25%',
        max_unavailable: '0',
      })
    })
  })

  it('switches to Custom when a number is edited', async () => {
    setup({ max_surge: '25%', max_unavailable: '25%' })
    const balanced = await screen.findByRole('radio', {
      name: /presets.balanced.name/,
    })
    expect(balanced).toHaveAttribute('aria-checked', 'true')
    const surge = document.getElementById('rollout-max_surge')!
    await userEvent.clear(surge)
    await userEvent.type(surge, '2')
    expect(balanced).toHaveAttribute('aria-checked', 'false')
    expect(screen.getAllByText(/presets.custom/).length).toBeGreaterThan(0)
  })

  it('blocks save while a value is invalid', async () => {
    setup({ max_surge: '25%', max_unavailable: '25%' })
    const surge = await waitFor(() => {
      const el = document.getElementById('rollout-max_surge')
      if (!el) throw new Error('not rendered')
      return el
    })
    await userEvent.clear(surge)
    await userEvent.type(surge, 'abc')
    expect(
      screen.getByRole('button', { name: /rolloutPolicy.save/ }),
    ).toBeDisabled()
  })
  it('warns before an unsaved edit is lost', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          json({
            app: 'web',
            strategy: 'rolling',
            replicas: 3,
            policy: { max_surge: '1' },
            progress: null,
          }),
        ),
      ),
    )
    render(
      <QueryClientProvider client={new QueryClient()}>
        <RolloutPolicyCard appName="web" />
      </QueryClientProvider>,
    )
    const surge = await waitFor(() => {
      const el = document.getElementById('rollout-max_surge')
      if (!el) throw new Error('not rendered')
      return el
    })
    await userEvent.clear(surge)
    await userEvent.type(surge, '2')
    const event = new Event('beforeunload', { cancelable: true })
    window.dispatchEvent(event)
    expect(event.defaultPrevented).toBe(true)
  })
})
