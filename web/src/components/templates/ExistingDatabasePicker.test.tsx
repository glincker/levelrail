import { screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderInRouter } from '@/test/renderInRouter'
import { ExistingDatabasePicker } from './ExistingDatabasePicker'

describe('ExistingDatabasePicker', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('says the database list failed instead of hiding the picker', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          new Response(JSON.stringify({ error: 'boom' }), { status: 500 }),
        ),
      ),
    )
    await renderInRouter(
      <ExistingDatabasePicker templateId="x" value="" onChange={() => {}} />,
    )
    expect(
      await screen.findByRole('button', { name: /retry|try again/i }),
    ).toBeInTheDocument()
  })
})
