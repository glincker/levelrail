import { act, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import { APP_SLOW_AFTER_MS } from '@/lib/firstApp'
import { NodeOnboardingPanel } from './NodeOnboardingPanel'

vi.mock('@/hooks/useBrand', () => ({
  useBrand: () => ({ ShortName: 'Levelrail' }),
}))

const onboarding = {
  node_id: 'n1',
  stage: 'needs_attention',
  reported: true,
  stale: false,
  domain: {},
  checks: [
    {
      id: 'docker',
      status: 'fail',
      detail: '',
      fix_command: 'sudo systemctl start docker',
    },
  ],
  summary: { pass: 0, warn: 0, fail: 1, unknown: 0, ready: false },
}

afterEach(() => {
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

describe('NodeOnboardingPanel', () => {
  it('adds hints when the server never contacts', async () => {
    vi.useFakeTimers()
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response('[]'))),
    )
    renderWithQueryI18n(<NodeOnboardingPanel nodeName="edge" />)
    expect(screen.queryByRole('alert')).toBeNull()
    await act(() => vi.advanceTimersByTimeAsync(APP_SLOW_AFTER_MS))
    expect(screen.getByRole('alert')).toBeVisible()
  })

  it('offers the CLI fix behind a button that names what it opens', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL) => {
        const url = typeof input === 'string' ? input : ''
        const body = url.endsWith('/onboarding')
          ? onboarding
          : [{ id: 'n1', name: 'edge' }]
        return Promise.resolve({
          ok: true,
          status: 200,
          json: () => Promise.resolve(body),
        } as unknown as Response)
      }),
    )
    const user = userEvent.setup()
    renderWithQueryI18n(<NodeOnboardingPanel nodeName="edge" />)
    const trigger = await screen.findByRole('button', {
      name: 'Show CLI fix command',
    })
    await user.click(trigger)
    expect(trigger).toHaveAttribute('aria-expanded', 'true')
    expect(screen.getByText('Failed checks: 1')).toBeVisible()
    expect(screen.getByRole('button', { name: 'Check again' })).toBeEnabled()
    expect(
      screen.getByRole('button', { name: /Copy all fix commands/ }),
    ).toBeEnabled()
  })
})
