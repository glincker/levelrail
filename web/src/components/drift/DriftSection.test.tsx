import { cleanup, screen } from '@testing-library/react'
import type { AnchorHTMLAttributes, ReactNode } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import { DriftSection } from './DriftSection'

vi.mock('@tanstack/react-router', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@tanstack/react-router')>()),
  Link: ({
    children,
    ...rest
  }: { children?: ReactNode } & AnchorHTMLAttributes<HTMLAnchorElement>) => (
    <a {...rest}>{children}</a>
  ),
}))

function serve(findings: unknown[]) {
  vi.stubGlobal(
    'fetch',
    vi.fn(() =>
      Promise.resolve(
        new Response(
          JSON.stringify({ findings, apps_checked: 1, routes_checked: 0 }),
        ),
      ),
    ),
  )
  renderWithQueryI18n(<DriftSection />)
}

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

describe('DriftSection', () => {
  it('lists a finding with its changed keys and a fix', async () => {
    serve([
      {
        id: 'abc',
        class: 'runtime',
        kind: 'app',
        resource: 'web',
        app: 'web',
        reason: 'env_pending',
        keys: ['PORT'],
        fix: { method: 'POST', path: '/api/v1/apps/web/apply-pending' },
      },
    ])
    expect(await screen.findByText(/PORT/)).toBeTruthy()
    expect(screen.getByRole('button', { name: 'Apply changes' })).toBeTruthy()
  })

  it('renders nothing when in sync', async () => {
    serve([])
    await vi.waitFor(() => {
      expect(fetch).toHaveBeenCalled()
    })
    expect(screen.queryByRole('heading')).toBeNull()
  })
})
