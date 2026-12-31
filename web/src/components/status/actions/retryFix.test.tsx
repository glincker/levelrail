import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import { FIX_ACTIONS } from './registry'
import { OpenFixPageAction } from './OpenFixPageAction'
import { ResendBucketWebhookAction } from './ResendBucketWebhookAction'
import { RunSleepScheduleAction } from './RunSleepScheduleAction'
import type { FixActionProps } from './shared'

vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({ role: 'admin', can: () => true }),
}))

function props(params: Record<string, string>): FixActionProps {
  return {
    item: {},
    feed: { id: 'x', subject: 'night', params },
  } as unknown as FixActionProps
}

describe('retry actions', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('are registered for their feed kinds', () => {
    expect(FIX_ACTIONS.sleep_schedule_failing).toBe(RunSleepScheduleAction)
    expect(FIX_ACTIONS.bucket_webhook_failing).toBe(ResendBucketWebhookAction)
    expect(FIX_ACTIONS.auto_promote_failed).toBe(OpenFixPageAction)
  })

  it('runs the failed action again and shows the refusal', async () => {
    const fn = vi.fn((_: string, init?: RequestInit) =>
      Promise.resolve(
        init?.method === 'POST'
          ? new Response(JSON.stringify({ error: 'app is frozen' }), {
              status: 409,
            })
          : new Response(
              JSON.stringify([{ id: 's1', last_result: 'wake failed: x' }]),
              { status: 200 },
            ),
      ),
    )
    vi.stubGlobal('fetch', fn)
    renderWithQueryI18n(
      <RunSleepScheduleAction {...props({ schedule_id: 's1' })} />,
    )
    await userEvent.click(
      await screen.findByRole('button', { name: 'Run night again' }),
    )
    expect(await screen.findByRole('alert')).toHaveTextContent('app is frozen')
    expect(
      fn.mock.calls.find(([, init]) => init?.method === 'POST')?.[1]?.body,
    ).toBe(JSON.stringify({ action: 'wake' }))
  })

  it('asks before replaying a failed sleep', async () => {
    const fn = vi.fn((_: string, init?: RequestInit) =>
      Promise.resolve(
        new Response(
          init?.method === 'POST'
            ? '{}'
            : JSON.stringify([{ id: 's1', last_result: 'sleep failed: x' }]),
          { status: 200 },
        ),
      ),
    )
    const posts = () =>
      fn.mock.calls.filter(([, init]) => init?.method === 'POST')
    vi.stubGlobal('fetch', fn)
    renderWithQueryI18n(
      <RunSleepScheduleAction {...props({ schedule_id: 's1' })} />,
    )
    await userEvent.click(
      await screen.findByRole('button', { name: 'Run night again' }),
    )
    const dialog = await screen.findByRole('dialog')
    expect(posts()).toHaveLength(0)
    await userEvent.click(
      within(dialog).getByRole('button', { name: 'Run again' }),
    )
    await waitFor(() => {
      expect(posts()[0]?.[1]?.body).toBe(JSON.stringify({ action: 'sleep' }))
    })
  })

  it('resends the failed bucket deliveries', async () => {
    const fn = vi.fn((url: string) => {
      void url
      return Promise.resolve(
        new Response(JSON.stringify({ queued: 2 }), { status: 200 }),
      )
    })
    vi.stubGlobal('fetch', fn)
    renderWithQueryI18n(
      <ResendBucketWebhookAction
        {...props({ bucket_id: 'b1', webhook_id: 'w1' })}
      />,
    )
    await userEvent.click(
      screen.getByRole('button', {
        name: 'Resend failed deliveries to night',
      }),
    )
    await waitFor(() => {
      expect(
        fn.mock.calls.some(([url]) =>
          url.endsWith('/buckets/b1/webhooks/w1/resend-failed'),
        ),
      ).toBe(true)
    })
  })
})
