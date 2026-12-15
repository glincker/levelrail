import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { ControlPlaneRunbookCard } from './ControlPlaneRunbookCard'

afterEach(() => {
  vi.unstubAllGlobals()
})

const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })

describe('ControlPlaneRunbookCard', () => {
  it('loads the runbook on demand', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          json({
            generated_at: '2026-12-13T10:00:00Z',
            markdown: '# Recovery runbook',
          }),
        ),
      ),
    )
    renderWithQueryI18n(<ControlPlaneRunbookCard />)
    await userEvent.setup().click(screen.getByRole('button', { name: 'Show' }))
    expect(await screen.findByText('# Recovery runbook')).toBeVisible()
    expect(screen.getByRole('button', { name: 'Copy' })).toBeEnabled()
  })

  it('shows the server error', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(json({ error: 'not configured' }, 501))),
    )
    renderWithQueryI18n(<ControlPlaneRunbookCard />)
    await userEvent.setup().click(screen.getByRole('button', { name: 'Show' }))
    expect(await screen.findByRole('alert')).toBeInTheDocument()
  })
})
