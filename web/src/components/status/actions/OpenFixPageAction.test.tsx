import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import { OpenFixPageAction } from './OpenFixPageAction'
import { FIX_ACTIONS } from './registry'
import type { FixActionProps } from './shared'

const push = vi.fn()
vi.mock('@tanstack/react-router', async (importOriginal) => ({
  ...(await importOriginal<object>()),
  useRouter: () => ({ history: { push } }),
}))

describe('OpenFixPageAction', () => {
  it.each([
    'smoke_failed',
    'stack_apply_failed',
    'publish_lock_waiting',
    'node_reboot_pending',
  ])('is registered for %s', (kind) => {
    expect(FIX_ACTIONS[kind]).toBe(OpenFixPageAction)
  })

  it('names the security page when the reboot is scheduled there', async () => {
    const props = {
      item: {},
      feed: {
        kind: 'node_reboot_pending',
        subject: 'local',
        link: '/security',
      },
    } as unknown as FixActionProps
    renderWithQueryI18n(<OpenFixPageAction {...props} />)
    await userEvent.click(
      await screen.findByRole('button', { name: 'Open security: local' }),
    )
    expect(push).toHaveBeenCalledWith('/security')
  })

  it('opens the fixing page, keeping its query', async () => {
    const props = {
      item: {},
      feed: {
        kind: 'stack_apply_failed',
        subject: 'shop',
        link: '/settings/stacks?stack=shop&rev=3',
      },
    } as unknown as FixActionProps
    renderWithQueryI18n(<OpenFixPageAction {...props} />)
    await userEvent.click(
      await screen.findByRole('button', { name: 'Open revision: shop' }),
    )
    expect(push).toHaveBeenCalledWith('/settings/stacks?stack=shop&rev=3')
  })
})
