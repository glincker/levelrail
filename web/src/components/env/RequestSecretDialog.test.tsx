import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderInRouter } from '@/test/renderInRouter'
import { RequestSecretDialog } from './RequestSecretDialog'

describe('RequestSecretDialog', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('opens from its trigger', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response(JSON.stringify({ items: [] })))),
    )
    await renderInRouter(<RequestSecretDialog appName="web" />)
    await userEvent.setup().click(await screen.findByRole('button'))
    expect(await screen.findByRole('dialog')).toBeInTheDocument()
  })
})
