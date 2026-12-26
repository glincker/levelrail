import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderInRouter } from '../../test/renderInRouter'
import { BringRunPanel } from './BringRunPanel'

const report = {
  managed_excluded: 0,
  candidates: [
    {
      id: 'compose:shop',
      name: 'shop',
      kind: 'compose_project',
      suggestion: 'watch',
      containers: [],
      would_create: [{ type: 'compose_app', name: 'shop' }],
      cannot_carry: [{ code: 'env_values', message: 'fallback' }],
      risks: [{ code: 'devices', message: 'fallback' }],
      unknowns: [],
    },
  ],
}

describe('BringRunPanel', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('shows what each choice changes and sends nothing', async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve(new Response(JSON.stringify(report))),
    )
    vi.stubGlobal('fetch', fetchMock)
    const user = userEvent.setup()
    await renderInRouter(<BringRunPanel />)
    const watch = await screen.findByRole('button', { name: 'Watch' })
    expect(watch).toHaveAttribute('aria-pressed', 'true')
    expect(screen.queryByText('Would create:')).not.toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Manage' }))
    expect(screen.getByText('Would create:')).toBeInTheDocument()
    expect(screen.getByText('Cannot be carried over')).toBeInTheDocument()
    expect(screen.getByText('Risks')).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Ignore' }))
    expect(screen.queryByText('Risks')).not.toBeInTheDocument()
    expect(fetchMock).toHaveBeenCalledTimes(1)
  })
})
