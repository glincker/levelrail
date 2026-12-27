import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import type { ReactNode } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '../../test/allI18n'
import type { SystemVolume } from '@/queries/systemVolumes'
import { VolumeUsers } from './VolumeUsers'

vi.mock('@tanstack/react-router', () => ({
  Link: (p: { children: ReactNode }) => <a href="#link">{p.children}</a>,
}))

function setup(volume: SystemVolume) {
  render(
    <AllI18n>
      <QueryClientProvider client={new QueryClient()}>
        <VolumeUsers volume={volume} />
      </QueryClientProvider>
    </AllI18n>,
  )
}

afterEach(() => vi.unstubAllGlobals())

describe('VolumeUsers', () => {
  it('names the app, links to its backups and says when none exists', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          Response.json({
            resources: [{ kind: 'volume', app_name: 'web', name: 'web-data' }],
          }),
        ),
      ),
    )
    setup({ name: 'web-data', mounted: false, used_by: ['web'] })
    expect(
      screen.getByRole('link', { name: 'web backups' }),
    ).toBeInTheDocument()
    expect(await screen.findByText('No good backup yet')).toBeInTheDocument()
  })

  it('links a database volume to its database', () => {
    setup({ name: 'db-main-data', mounted: false, owner: 'database:main' })
    expect(
      screen.getByRole('link', { name: 'main database' }),
    ).toBeInTheDocument()
  })
})
