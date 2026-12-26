import type { ReactNode } from 'react'
import { screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { IncidentChangesList } from './IncidentChangesList'
import { renderWithQuery } from '@/test/renderWithQuery'

vi.mock('@tanstack/react-router', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@tanstack/react-router')>()),
  useRouter: () => ({}),
  Link: ({ children }: { children: ReactNode }) => <a href="#">{children}</a>,
}))

vi.mock('../RollbackOfferButton', () => ({
  RollbackOfferButton: (p: { appName: string; forDeployId: string }) => (
    <button type="button">{`rollback ${p.appName} ${p.forDeployId}`}</button>
  ),
}))

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('IncidentChangesList', () => {
  it('lists changes with truncation and audit not included states', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          Response.json({
            since: '2026-10-29T09:00:00Z',
            impact_at: '2026-10-29T10:00:00Z',
            until: '2026-10-29T11:00:00Z',
            entries: [
              {
                at: '2026-10-29T09:30:00Z',
                kind: 'deploy',
                phase: 'before_impact',
                app: 'web',
                summary: 'deployed abc123',
                ref: 'd1',
              },
            ],
            truncated: true,
            truncated_sources: ['restart'],
            audit_included: false,
            alerts_included: true,
          }),
        ),
      ),
    )
    renderWithQuery(<IncidentChangesList id="inc_1" />)
    expect(await screen.findByText('deployed abc123')).toBeInTheDocument()
    expect(screen.getByText(/List truncated.*restart/)).toBeInTheDocument()
    expect(
      screen.getByText(/Audit entries are not included/),
    ).toBeInTheDocument()
    expect(screen.queryByText(/Alert entries are not/)).not.toBeInTheDocument()
    expect(
      screen.getByRole('button', { name: 'rollback web d1' }),
    ).toBeInTheDocument()
  })
})
