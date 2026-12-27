import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import {
  expectCallOnlyAfterConfirm,
  stubApi,
  writes,
} from '../../test/confirmGate'
import { renderInRouter } from '../../test/renderInRouter'
import { AppStatusPageCard } from './AppStatusPageCard'

afterEach(() => {
  vi.unstubAllGlobals()
})

async function renderCard(enabled: boolean) {
  const mock = stubApi(() => ({
    app: 'web',
    enabled,
    title: 'web',
    page_enabled: true,
    public_path: '/status',
  }))
  await renderInRouter(<AppStatusPageCard app="web" />)
  const toggle = await screen.findByRole('switch')
  return { mock, toggle }
}

describe('AppStatusPageCard', () => {
  it('withdraws only after the confirm', async () => {
    const { mock, toggle } = await renderCard(true)
    await expectCallOnlyAfterConfirm(
      toggle,
      'Remove from status page',
      writes(mock),
      'PUT /api/v1/apps/web/status-page',
    )
    expect(mock.mock.calls.map(([, init]) => init?.body)).toContain(
      '{"enabled":false}',
    )
  })

  it('publishes at once, without a confirm', async () => {
    const { mock, toggle } = await renderCard(false)
    await userEvent.click(toggle)
    expect(screen.queryByRole('dialog')).toBeNull()
    expect(mock.mock.calls.map(([, init]) => init?.body)).toContain(
      '{"enabled":true}',
    )
  })
})
