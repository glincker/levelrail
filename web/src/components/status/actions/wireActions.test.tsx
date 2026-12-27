import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import { DeployNowAction } from './DeployNowAction'
import { ExternalStartAction } from './ExternalStartAction'
import { FIX_ACTIONS } from './registry'
import type { FixActionProps } from './shared'

vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({ role: 'admin', can: () => true }),
}))

function props(params: Record<string, string>): FixActionProps {
  return {
    item: {},
    feed: { id: 'x', subject: 'web', params },
  } as unknown as FixActionProps
}

function stubFetch() {
  const fn = vi.fn((url: string, init?: RequestInit) => {
    void init
    const body = url.endsWith('/scheduled-deploys')
      ? [{ id: 'sd_1', kind: 'image', image: 'nginx:2' }]
      : {}
    return Promise.resolve(new Response(JSON.stringify(body), { status: 200 }))
  })
  vi.stubGlobal('fetch', fn)
  return fn
}

describe('external app and missed deploy actions', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('are registered for their feed kinds', () => {
    expect(FIX_ACTIONS.external_app_down).toBe(ExternalStartAction)
    expect(FIX_ACTIONS.scheduled_deploy_missed).toBe(DeployNowAction)
  })

  it('starts the stopped external app', async () => {
    const fetchFn = stubFetch()
    renderWithQueryI18n(<ExternalStartAction {...props({ app: 'web' })} />)
    await userEvent.click(
      await screen.findByRole('button', { name: 'Start web' }),
    )
    await waitFor(() => {
      expect(
        fetchFn.mock.calls.some(([url]) =>
          url.endsWith('/external-apps/web/start'),
        ),
      ).toBe(true)
    })
  })

  it('deploys the missed image after a confirm', async () => {
    const fetchFn = stubFetch()
    renderWithQueryI18n(
      <DeployNowAction
        {...props({ app: 'web', scheduled_deploy_id: 'sd_1' })}
      />,
    )
    await userEvent.click(
      await screen.findByRole('button', { name: 'Deploy web now' }),
    )
    await userEvent.click(screen.getByRole('button', { name: 'Deploy now' }))
    await waitFor(() => {
      expect(
        fetchFn.mock.calls.some(
          ([url, init]) =>
            url.endsWith('/apps/web/deploys') &&
            typeof init?.body === 'string' &&
            init.body.includes('nginx:2'),
        ),
      ).toBe(true)
    })
  })
})
