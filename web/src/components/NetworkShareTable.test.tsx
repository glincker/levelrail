import { describe, expect, it } from 'vitest'
import { render, screen } from '@testing-library/react'
import type { NetworkShare } from '../types/networkShare'
import { NetworkShareTable } from './NetworkShareTable'
import { Providers } from './networkShares/testProviders'

const share = (protocol: 'nfs' | 'cifs'): NetworkShare => ({
  id: protocol,
  name: protocol,
  protocol,
  host: 'nas.local',
  remote_path: '/data',
  created_at: '2026-01-01T00:00:00Z',
})

const table = (shares: NetworkShare[]) =>
  render(
    <Providers>
      <NetworkShareTable shares={shares} />
    </Providers>,
  )

describe('NetworkShareTable', () => {
  it('offers the password change only when a CIFS share exists', () => {
    const { unmount } = table([share('nfs')])
    expect(screen.queryByRole('button', { name: 'change.button' })).toBeNull()
    unmount()
    table([share('cifs')])
    expect(
      screen.getByRole('button', { name: 'change.button' }),
    ).toBeInTheDocument()
  })
})
