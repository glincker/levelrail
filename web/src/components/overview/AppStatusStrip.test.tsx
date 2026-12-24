import { fireEvent, render, screen } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { AppDetail } from '../../types/appDetail'
import { AppStatusStrip } from './AppStatusStrip'

const reach = vi.hoisted<{
  value: {
    reach: { state: string; reason: string }
    shareUrl: string | null
  }
}>(() => ({
  value: {
    reach: { state: 'reachable', reason: 'ok' },
    shareUrl: 'https://web.example.com',
  },
}))

vi.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (k: string) => k }),
}))
vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: React.ReactNode }) => (
    <a href="#x">{children}</a>
  ),
}))
vi.mock('../../queries/gitSources', () => ({
  useGitSource: () => ({ data: undefined }),
}))
vi.mock('./useUrlReachability', () => ({
  useUrlReachability: () => reach.value,
}))
vi.mock('./LastChange', () => ({ LastChange: () => null }))
vi.mock('./AutoUrlInfo', () => ({ AutoUrlInfo: () => null }))
vi.mock('./TagChips', () => ({ TagChips: () => null }))
vi.mock('../apps/AppHeaderBadges', () => ({ AppHeaderBadges: () => null }))

const app = { name: 'web' } as AppDetail
const attempts = [
  {
    id: 'd1',
    service_name: 'web',
    image: 'i',
    status: 'succeeded',
    started_at: '2026-01-01T00:00:00Z',
  },
] as never

function strip() {
  return render(
    <AppStatusStrip
      app={app}
      attempts={attempts}
      url="https://web.example.com"
      attentionCount={0}
    />,
  )
}

describe('AppStatusStrip', () => {
  beforeEach(() => {
    localStorage.clear()
  })

  it('shows the health suggestion and leaves the numbers to the tiles', () => {
    strip()
    expect(screen.queryByText('state.succeeded')).toBeNull()
    expect(screen.getByText('status.health.add')).toBeInTheDocument()
  })

  it('remembers a dismissed health suggestion per app', () => {
    const { unmount } = strip()
    fireEvent.click(screen.getByLabelText('status.health.dismiss'))
    expect(screen.queryByText('status.health.add')).toBeNull()
    unmount()
    strip()
    expect(screen.queryByText('status.health.add')).toBeNull()
    expect(screen.getByText('status.health.none')).toBeInTheDocument()
  })

  it('keeps the QR icon when the address cannot be shared', () => {
    const { unmount } = strip()
    expect(screen.getByLabelText('status.qr.open')).toBeInTheDocument()
    unmount()
    reach.value = {
      reach: { state: 'local_only', reason: 'local_host' },
      shareUrl: null,
    }
    strip()
    expect(screen.getByLabelText('status.qr.open')).toBeInTheDocument()
    expect(screen.getByText('status.chip.local_only')).toBeInTheDocument()
  })
})
