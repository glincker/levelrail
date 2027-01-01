import { describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import { BrandContext } from '@/lib/brandContext'
import type { Brand } from '@/types/brand'
import type { NodeResource } from '@/types/nodeDetail'
import { NodeOfflineBanner } from '../NodeOfflineBanner'
import { NodeOfflineHelp } from './NodeOfflineHelp'

vi.mock('@tanstack/react-router', () => ({ Link: () => null }))

const node: NodeResource = {
  id: 'n1',
  name: 'worker-b',
  status: 'offline',
  schedulable: true,
  accepts_app_workloads: true,
  accepts_build_workloads: false,
  last_seen_at: '2026-01-01T00:00:00Z',
  created_at: '2026-01-01T00:00:00Z',
  is_local: false,
}

function show(ui: React.ReactNode) {
  return renderWithQueryI18n(
    <BrandContext.Provider value={{ ShortName: 'LR' } as Brand}>
      {ui}
    </BrandContext.Provider>,
  )
}

describe('offline node help', () => {
  it('renders for an offline node only', () => {
    show(<NodeOfflineHelp node={node} />)
    expect(document.body.textContent).toContain('journalctl -u lr-agent')
  })

  it('stays away from a ready node', () => {
    show(<NodeOfflineHelp node={{ ...node, status: 'online' }} />)
    expect(document.body.textContent).not.toContain('journalctl')
  })

  it('puts the log command in the app banner', () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(Response.json([]))),
    )
    show(
      <NodeOfflineBanner
        nodeName="worker-b"
        conditions={[
          {
            Type: 'Ready',
            Status: 'False',
            Reason: 'NodeOffline',
            Message: 'offline',
            LastTransitionTime: '2026-01-01T00:00:00Z',
          },
        ]}
      />,
    )
    expect(document.body.textContent).toContain('journalctl -u lr-agent')
    vi.unstubAllGlobals()
  })
})
