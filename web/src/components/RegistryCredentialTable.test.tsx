import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderInRouter } from '../test/renderInRouter'
import { RegistryCredentialTable } from './RegistryCredentialTable'

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('RegistryCredentialTable', () => {
  it('filters credentials by name, host or username', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(Response.json({ services: [] }))),
    )
    await renderInRouter(
      <RegistryCredentialTable
        credentials={[
          {
            id: 'a',
            name: 'alpha',
            registry_host: 'ghcr.io',
            username: 'ci-bot',
            created_at: '2026-01-01T00:00:00Z',
          },
          {
            id: 'b',
            name: 'beta',
            registry_host: 'quay.io',
            username: 'release',
            created_at: '2026-01-01T00:00:00Z',
          },
        ]}
      />,
    )
    await userEvent.type(
      await screen.findByRole('searchbox', { name: 'Filter the list' }),
      'quay',
    )
    expect(screen.queryAllByText('beta').length).toBeGreaterThan(0)
    expect(screen.queryByText('alpha')).not.toBeInTheDocument()
  })
})
