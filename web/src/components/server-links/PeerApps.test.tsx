import { render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { AllI18n } from '../../test/allI18n'
import { PeerApps } from './PeerApps'

let result: Record<string, unknown> = {}

vi.mock('../../queries/serverLinks', () => ({
  isPeerOffline: (e: Error) => e.message === 'offline',
  useServerLinkPeerStatus: () => result,
}))

const view = () =>
  render(
    <AllI18n>
      <PeerApps id="l1" />
    </AllI18n>,
  )

const app = (name: string, health: string) => ({
  project: 'p',
  name,
  health,
})

describe('PeerApps', () => {
  it('puts down apps first and marks the source', () => {
    result = {
      data: {
        apps: [app('ok', 'healthy'), app('bad', 'down')],
        truncated: false,
      },
      error: null,
    }
    view()
    const rows = screen.getAllByRole('listitem')
    expect(rows[0]?.textContent).toContain('p / bad')
    expect(screen.getByText('reported by the other server')).toBeInTheDocument()
  })

  it('says unreachable and stale', () => {
    result = {
      data: { apps: [app('ok', 'healthy')], truncated: false },
      error: new Error('offline'),
      dataUpdatedAt: 0,
    }
    view()
    expect(screen.getByRole('alert').textContent).toContain('Unreachable')
    expect(screen.getByText(/Old answer/)).toBeInTheDocument()
  })
})
