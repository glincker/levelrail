import { screen } from '@testing-library/react'
import { afterEach, describe, it, vi } from 'vitest'
import { IpListCard } from './IpListCard'
import type { FirewallActions } from './useFirewallActions'
import type { FwRule } from '../../queries/firewallEdge'
import { expectCallOnlyAfterConfirm, stubApi, writes } from '@/test/confirmGate'
import { renderWithQueryI18n } from '@/test/renderWithQuery'

afterEach(() => vi.unstubAllGlobals())

const rule: FwRule = {
  id: 'r1',
  name: 'block 203.0.113.7',
  enabled: true,
  position: 1,
  action: 'deny',
  conditions: [{ field: 'ip', op: 'in_cidr', value: '203.0.113.7' }],
  hits: { total: 0, sparkline: [] },
}

describe('IpListCard', () => {
  it.each(['block', 'bypass'] as const)(
    'asks before it removes a %s address',
    async (kind) => {
      const fetchMock = stubApi(() => ({}))
      renderWithQueryI18n(
        <IpListCard
          kind={kind}
          rules={[rule]}
          scope=""
          actions={{} as FirewallActions}
        />,
      )
      await expectCallOnlyAfterConfirm(
        await screen.findByRole('button', { name: 'Remove 203.0.113.7' }),
        'Remove 203.0.113.7',
        writes(fetchMock),
        'DELETE /api/v1/firewall/edge/rules/r1',
      )
    },
  )
})
