import { screen } from '@testing-library/react'
import { afterEach, describe, it, vi } from 'vitest'
import { PrivateRulesPanel } from './PrivateRulesPanel'
import { expectCallOnlyAfterConfirm, stubApi, writes } from '@/test/confirmGate'
import { renderWithQueryI18n } from '@/test/renderWithQuery'

vi.mock('../../../hooks/useIsRoot', () => ({ useIsRoot: () => true }))

afterEach(() => vi.unstubAllGlobals())

describe('PrivateRulesPanel', () => {
  it('asks before it removes a rule', async () => {
    const fetchMock = stubApi(() => ({}))
    renderWithQueryI18n(
      <PrivateRulesPanel
        apps={['web', 'db']}
        rules={[
          {
            id: 'r1',
            from: 'web',
            to: 'db',
            created_at: '2026-01-01T00:00:00Z',
          },
        ]}
      />,
    )
    await expectCallOnlyAfterConfirm(
      screen.getByRole('button', { name: 'Remove' }),
      'Remove',
      writes(fetchMock),
      'DELETE /api/v1/private-networks/rules/r1',
    )
  })
})
