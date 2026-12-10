import { render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { NewSurfacesProviders } from '../test/NewSurfacesProviders'
import { jsonResponse } from '../test/newSurfacesI18n'
import { AppBaseImageCard } from './AppBaseImageCard'

vi.mock('@/components/ui/toast', () => ({ toast: { add: vi.fn() } }))

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('AppBaseImageCard', () => {
  it('offers a rebuild without claiming a security fix', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          jsonResponse({
            check_enabled: true,
            recorded: true,
            update_available: true,
            security_fix: false,
            rebuild: { available: true },
            images: [
              {
                ref: 'node:22-alpine',
                built_digest: 'sha256:aa',
                latest_digest: 'sha256:bb',
                updated: true,
                security_fix: false,
                checked_at: '2026-12-01T18:00:00Z',
              },
            ],
          }),
        ),
      ),
    )
    render(
      <NewSurfacesProviders>
        <AppBaseImageCard appName="web" />
      </NewSurfacesProviders>,
    )
    expect(await screen.findByText('Base image updated')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Rebuild' })).toBeEnabled()
    expect(screen.queryByText(/Security fix/)).not.toBeInTheDocument()
  })
})
