import { fireEvent, render, screen } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import i18n from '../i18n'
import type { DeployAttempt } from '../types/deployAttempt'
import { DeployCauseBanner } from './DeployCauseBanner'

await i18n.loadNamespaces('connectSetup')

const redeploy = vi.fn()
let detail: Record<string, unknown> = {}

vi.mock('../queries/deployDetail', () => ({
  useDeployDetail: () => ({ data: detail }),
}))
vi.mock('../hooks/useRedeployApp', () => ({
  useRedeployApp: () => ({ isPending: false, redeploy }),
}))
vi.mock('@tanstack/react-router', () => ({
  Link: ({ to }: { to: string }) => <a href={to}>link</a>,
}))

const attempt: DeployAttempt = {
  id: 'd1',
  service_name: 'web',
  image: 'web:1',
  status: 'failed',
  started_at: '2026-01-01T00:00:00Z',
}

describe('DeployCauseBanner', () => {
  beforeEach(() => {
    detail = {}
    redeploy.mockClear()
  })

  it('renders nothing when the server sets neither field', () => {
    const { container } = render(
      <DeployCauseBanner appName="web" attempt={attempt} />,
    )
    expect(container.firstChild).toBeNull()
  })

  it('shows the platform cause as sent and retries', () => {
    detail = { control_plane_cause: 'disk_full' }
    render(<DeployCauseBanner appName="web" attempt={attempt} />)
    expect(screen.getByRole('status').textContent).toContain('disk_full')
    fireEvent.click(screen.getByRole('button', { name: /Retry/ }))
    expect(redeploy).toHaveBeenCalledTimes(1)
  })

  it('links registry credentials when the pull was refused', () => {
    detail = { registry_pull_denied: true }
    render(<DeployCauseBanner appName="web" attempt={attempt} />)
    expect(screen.getByRole('status').querySelector('a')).not.toBeNull()
  })
})
