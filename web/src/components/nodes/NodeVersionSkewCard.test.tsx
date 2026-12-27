import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { NodeVersionSkewCard } from './NodeVersionSkewCard'

const root = vi.hoisted(() => ({ value: true }))
vi.mock('../../hooks/useIsRoot', () => ({ useIsRoot: () => root.value }))

afterEach(() => {
  root.value = true
  vi.unstubAllGlobals()
})

const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })

function stub(state: string, post = () => json({})) {
  const fetchMock = vi.fn((_url: string, init?: RequestInit) =>
    Promise.resolve(
      init?.method === 'POST'
        ? post()
        : json({
            control_plane_version: '2.0.4',
            behind: 1,
            plan: [],
            auto_update: true,
            rollout: { state, wave_size: 1, halted: false },
          }),
    ),
  )
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

const posts = (mock: ReturnType<typeof stub>) =>
  mock.mock.calls.filter(([, init]) => init?.method === 'POST')

const button = (name: string) => screen.queryByRole('button', { name })

describe('NodeVersionSkewCard', () => {
  it.each([
    ['staged', ['Pause rollout', 'Stop rollout']],
    ['resumed', ['Pause rollout', 'Stop rollout']],
    ['paused', ['Resume rollout', 'Stop rollout']],
    ['aborted', ['Resume rollout']],
  ])('offers the buttons that fit a %s rollout', async (state, shown) => {
    stub(state)
    renderWithQueryI18n(<NodeVersionSkewCard />)
    await screen.findByRole('button', { name: shown[0] })
    for (const name of ['Pause rollout', 'Resume rollout', 'Stop rollout']) {
      expect(button(name) !== null).toBe(shown.includes(name))
    }
  })

  it('asks before stopping', async () => {
    const fetchMock = stub('staged')
    renderWithQueryI18n(<NodeVersionSkewCard />)
    const user = userEvent.setup()
    await user.click(
      await screen.findByRole('button', { name: 'Stop rollout' }),
    )
    expect(screen.getByText('Stop this rollout?')).toBeInTheDocument()
    expect(posts(fetchMock)).toHaveLength(0)
    await user.click(screen.getByRole('button', { name: 'Stop rollout' }))
    await waitFor(() => {
      expect(posts(fetchMock)[0]?.[0]).toBe(
        '/api/v1/agent-update/rollout/abort',
      )
    })
  })

  it('refetches and shows the message on a 409', async () => {
    const fetchMock = stub('staged', () =>
      json({ error: 'the rollout is already paused' }, 409),
    )
    renderWithQueryI18n(<NodeVersionSkewCard />)
    const user = userEvent.setup()
    await user.click(
      await screen.findByRole('button', { name: 'Pause rollout' }),
    )
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'the rollout is already paused',
    )
    expect(fetchMock.mock.calls.length).toBeGreaterThanOrEqual(3)
  })

  it('turns automatic agent updates on from the card', async () => {
    const fetchMock = vi.fn((_url: string, init?: RequestInit) =>
      Promise.resolve(
        json(
          init?.method === 'PUT'
            ? {}
            : {
                control_plane_version: '2.0.4',
                behind: 1,
                plan: [],
                auto_update: false,
              },
        ),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    renderWithQueryI18n(<NodeVersionSkewCard />)
    await userEvent.setup().click(
      await screen.findByRole('button', {
        name: 'Turn on automatic updates',
      }),
    )
    await waitFor(() => {
      const put = fetchMock.mock.calls.find(([, i]) => i?.method === 'PUT')
      expect(put?.[0]).toContain('nodes.agent_auto_update')
    })
  })

  it('hides the buttons from non-root users', async () => {
    root.value = false
    stub('staged')
    renderWithQueryI18n(<NodeVersionSkewCard />)
    await screen.findByText(/1 agent is behind/)
    expect(button('Pause rollout')).toBeNull()
  })
})
